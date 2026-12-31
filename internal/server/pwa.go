package server

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"strings"
	"sync"
)

// The second screen can be installed as an app (PWA). Browsers request these
// files without login, and they contain nothing private.

// manifest only covers the second screen, but links to other pages stay in the app.
const manifest = `{
  "id": "/now",
  "name": "dstask",
  "short_name": "dstask",
  "description": "Active and next tasks",
  "start_url": "/now",
  "scope": "/",
  "display": "standalone",
  "background_color": "#0d1117",
  "theme_color": "#0d1117",
  "icons": [
    {"src": "/icon-192.png", "sizes": "192x192", "type": "image/png"},
    {"src": "/icon-512.png", "sizes": "512x512", "type": "image/png"},
    {"src": "/icon-maskable-512.png", "sizes": "512x512", "type": "image/png", "purpose": "maskable"}
  ]
}
`

// serviceWorker shows offlinePage if the computer cannot be reached. It is only
// registered for /now, so the pages on the computer do not depend on it. A
// proxy answers with 502 to 504 if the app is not running.
var serviceWorker = `const offline = ` + "`" + offlinePage + "`" + `;
self.addEventListener('install', ()=>self.skipWaiting());
self.addEventListener('activate', e=>e.waitUntil(self.clients.claim()));
self.addEventListener('fetch', e=>{
  if (e.request.mode !== 'navigate') return;
  const page = ()=>new Response(offline, { headers: { 'Content-Type': 'text/html; charset=utf-8' } });
  e.respondWith(fetch(e.request).then(res=>res.status >= 502 && res.status <= 504 ? page() : res, page));
});
`

// offlinePage must not contain backticks, backslashes or ${.
const offlinePage = touchHead + `</style></head><body>
<h1>dstask</h1>
<div class="flash warning" role="alert">Your computer cannot be reached. Is it on, is dstask-web running, and is this device in the same network or VPN?</div>
<p>This page opens the tasks as soon as the connection is back.</p>
<button class="main" onclick="location.replace('/now')">Try again</button>
<script>
setInterval(()=>fetch('/healthz', { cache: 'no-store' }).then(res=>{ if (res.ok) location.replace('/now'); }, ()=>{}), 5000);
</script>
</body></html>`

// drawIcon draws the favicon as PNG, because phones do not accept SVG. Without
// rounding, the system cuts the icon into its own shape.
func drawIcon(size int, rounded bool) []byte {
	check := [][2]float64{{26, 44}, {14, 32}, {18, 28}, {26, 36}, {46, 16}, {50, 20}}
	inCheck := func(x, y float64) bool {
		in := false
		for i, j := 0, len(check)-1; i < len(check); j, i = i, i+1 {
			a, b := check[i], check[j]
			if (a[1] > y) != (b[1] > y) && x < (b[0]-a[0])*(y-a[1])/(b[1]-a[1])+a[0] {
				in = !in
			}
		}
		return in
	}
	inShape := func(x, y float64) bool {
		const radius = 12
		dx, dy := max(radius-x, x-(64-radius), 0), max(radius-y, y-(64-radius), 0)
		return !rounded || dx*dx+dy*dy <= radius*radius
	}
	const samples = 4 // per direction, for smooth edges
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for py := 0; py < size; py++ {
		for px := 0; px < size; px++ {
			shape, white := 0, 0
			for i := 0; i < samples*samples; i++ {
				x := (float64(px) + (float64(i%samples)+0.5)/samples) * 64 / float64(size)
				y := (float64(py) + (float64(i/samples)+0.5)/samples) * 64 / float64(size)
				if inShape(x, y) {
					shape++
					if inCheck(x, y) {
						white++
					}
				}
			}
			if shape == 0 {
				continue
			}
			mix := func(blue int) uint8 { return uint8((blue*(shape-white) + 255*white) / shape) }
			img.SetNRGBA(px, py, color.NRGBA{mix(0x03), mix(0x66), mix(0xd6), uint8(255 * shape / (samples * samples))})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img) // cannot fail when writing to memory
	return buf.Bytes()
}

// publicFiles are served without login.
var publicFiles = map[string]struct {
	contentType string
	content     func() []byte
}{
	"/favicon.svg":           {"image/svg+xml; charset=utf-8", func() []byte { return []byte(faviconSVG) }},
	"/manifest.webmanifest":  {"application/manifest+json", func() []byte { return []byte(manifest) }},
	"/sw.js":                 {"text/javascript; charset=utf-8", func() []byte { return []byte(serviceWorker) }},
	"/icon-192.png":          {"image/png", sync.OnceValue(func() []byte { return drawIcon(192, true) })},
	"/icon-512.png":          {"image/png", sync.OnceValue(func() []byte { return drawIcon(512, true) })},
	"/icon-maskable-512.png": {"image/png", sync.OnceValue(func() []byte { return drawIcon(512, false) })},
	"/apple-touch-icon.png":  {"image/png", sync.OnceValue(func() []byte { return drawIcon(180, false) })},
}

// servePublicFile reports whether the request was for a public file.
func servePublicFile(w http.ResponseWriter, r *http.Request) bool {
	file, ok := publicFiles[r.URL.Path]
	if !ok || r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	w.Header().Set("Content-Type", file.contentType)
	maxAge := 0 // always check for a new service worker and manifest
	if strings.HasPrefix(file.contentType, "image/") {
		maxAge = 86400
	}
	w.Header().Set("Cache-Control", fmt.Sprintf("max-age=%d", maxAge))
	_, _ = w.Write(file.content())
	return true
}
