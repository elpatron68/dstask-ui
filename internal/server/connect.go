package server

import (
	"fmt"
	"html/template"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"rsc.io/qr"

	"github.com/elpatron68/dstask-ui/internal/auth"
	"github.com/elpatron68/dstask-ui/internal/config"
)

// appAddress is an address where other devices may reach the app.
type appAddress struct {
	Base string // e.g. http://192.168.1.5:8080
	Name string // network interface
}

// appAddresses returns the addresses for other devices, the most likely first.
func (s *Server) appAddresses(r *http.Request) []appAddress {
	var addresses []appAddress
	scheme := "http"
	if auth.IsHTTPS(r) {
		scheme = "https"
	}
	// The address that the browser uses, if it is not local. This also covers
	// proxies and VPNs.
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if ip := net.ParseIP(strings.Trim(host, "[]")); host != "" && host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		addresses = append(addresses, appAddress{scheme + "://" + r.Host, "current address"})
	}
	if config.IsLocalAddress(s.ListenAddr) {
		return addresses
	}
	listenHost, port, err := net.SplitHostPort(s.ListenAddr)
	if err != nil {
		return addresses
	}
	only := net.ParseIP(listenHost)
	for _, ip := range networkIPs() {
		base := "http://" + net.JoinHostPort(ip.Base, port)
		if only != nil && !only.IsUnspecified() && only.String() != ip.Base || len(addresses) > 0 && addresses[0].Base == base {
			continue
		}
		addresses = append(addresses, appAddress{base, ip.Name})
	}
	return addresses
}

// networkIPs returns the IPv4 addresses of this computer. The one used for
// connections to the internet comes first, before those of virtual networks.
func networkIPs() []appAddress {
	preferred := ""
	// Connecting UDP sends nothing, but selects the network interface
	if conn, err := net.Dial("udp4", "192.0.2.1:9"); err == nil {
		preferred, _, _ = net.SplitHostPort(conn.LocalAddr().String())
		conn.Close()
	}
	var ips []appAddress
	interfaces, _ := net.Interfaces()
	for _, i := range interfaces {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.IsGlobalUnicast() {
				ips = append(ips, appAddress{n.IP.String(), i.Name})
			}
		}
	}
	sort.SliceStable(ips, func(a, b int) bool { return ips[a].Base == preferred && ips[b].Base != preferred })
	return ips
}

// qrSVG renders text as QR code. Scanners need dark modules on a light
// background, so it does not follow the dark mode.
func qrSVG(text string) (template.HTML, error) {
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return "", err
	}
	const border = 4
	var path strings.Builder
	for y := 0; y < code.Size; y++ {
		for x := 0; x < code.Size; x++ {
			if code.Black(x, y) {
				fmt.Fprintf(&path, "M%d %dh1v1h-1z", x+border, y+border)
			}
		}
	}
	size := code.Size + 2*border
	return template.HTML(fmt.Sprintf(`<svg class="qr" xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" role="img" aria-label="QR code" shape-rendering="crispEdges" style="width:min(80vw,320px);display:block"><path fill="#fff" d="M0 0h%dv%dH0z"/><path fill="#000" d="%s"/></svg>`,
		size, size, size, size, path.String())), nil
}

// handleConnect shows a QR code that opens the second screen on a phone. It
// contains the user name, but no password.
func (s *Server) handleConnect(w http.ResponseWriter, r *http.Request) {
	username, _ := auth.UsernameFromRequest(r)
	addresses := s.appAddresses(r)
	data := map[string]any{"User": username, "Addresses": addresses, "Active": "connect", "Flash": s.getFlash(r)}
	if s.userStore.CheckPassword(username, "admin") {
		// The app refuses this password on a network address, but it does not
		// notice a proxy or VPN in front of it
		data["DefaultPassword"] = true
	} else if len(addresses) > 0 {
		selected := addresses[0]
		for _, a := range addresses {
			if a.Base == r.URL.Query().Get("address") {
				selected = a
			}
		}
		link := selected.Base + "/login?user=" + url.QueryEscape(username)
		code, err := qrSVG(link)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		data["Selected"], data["Link"], data["QR"] = selected.Base, link, code
		data["Insecure"] = strings.HasPrefix(link, "http://")
	}
	t := template.Must(s.layoutTpl.Clone())
	template.Must(t.New("content").Parse(`<h2>Connect phone</h2>
{{if .QR}}<p>Scan this code with the camera of your phone or tablet and log in as <strong>{{.User}}</strong>. It opens the <a href="/now" target="_blank">second screen</a>.</p>
{{.QR}}
<p><a href="{{.Link}}" target="_blank">{{.Link}}</a></p>
{{if gt (len .Addresses) 1}}<p>If the phone cannot open the link, try another address of this computer:</p>
<ul>{{range .Addresses}}<li>{{if eq .Base $.Selected}}<strong>{{.Base}}</strong>{{else}}<a href="/connect?address={{.Base}}">{{.Base}}</a>{{end}} ({{.Name}})</li>{{end}}</ul>{{end}}
<p>The phone must be in the same network, and the firewall of this computer must allow the connection.
{{if .Insecure}}The connection is not encrypted, so only use it in a network that you trust.{{end}}</p>
<h3>Install as app</h3>
{{if .Insecure}}<p>With HTTPS, for example through Tailscale, phones can install the second screen as an app and keep the display on. The README describes how. On an iPhone, "Share" → "Add to Home Screen" also works without HTTPS.</p>
{{else}}<ul><li>Android: open the menu of Chrome and choose "Install app" or "Add to home screen".</li><li>iPhone and iPad: choose "Share" → "Add to Home Screen". The app may ask you to log in once more.</li></ul>{{end}}
{{else if .DefaultPassword}}<div class="flash warning">Set your own password first. With the default password, everybody in your network or VPN could log in.</div>
<p>Restart the app with a new password, for example in PowerShell:</p>
<pre>$env:DSTWEB_PASS = "your-own-password"</pre>
{{else}}<p>The app is only available on this computer, so a phone cannot open it. To change that, restart the app with your own password and a network address:</p>
<p>Windows (PowerShell):</p>
<pre>$env:DSTWEB_PASS = "your-own-password"
.\dstask-web.exe -listen :8080</pre>
<p>Linux and macOS:</p>
<pre>DSTWEB_PASS=your-own-password ./dstask-web -listen :8080</pre>
<p>Then open this page again. The connection is not encrypted, so only do this in a network that you trust. The README describes how to use HTTPS with Tailscale instead.</p>{{end}}`))
	data["ShowCmdLog"], data["CmdEntries"], data["MoreURL"], data["CanShowMore"], data["ReturnURL"] = s.footerData(r, username)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = t.Execute(w, data)
}
