package server

import (
	"bufio"
	"crypto/rand"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/elpatron68/dstask-ui/internal/auth"
	"github.com/elpatron68/dstask-ui/internal/config"
	"github.com/elpatron68/dstask-ui/internal/dstask"
	applog "github.com/elpatron68/dstask-ui/internal/log"
	"github.com/elpatron68/dstask-ui/internal/music"
	"github.com/elpatron68/dstask-ui/internal/ui"
	"github.com/elpatron68/dstask-ui/internal/version"
)

type Server struct {
	userStore auth.UserStore
	mux       *http.ServeMux
	layoutTpl *template.Template
	cfg       *config.Config
	runner    *dstask.Runner
	cmdStore  *ui.CommandLogStore
	uiCfg     config.UIConfig
	musicMu   sync.Mutex // guards the station files
	syncMu    sync.Mutex // guards syncs
	syncs     map[string]*syncState
	syncDelay time.Duration

	sessions   *auth.Sessions
	loginDelay time.Duration // after a wrong password
	// sources is nil unless UseDataDir was called
	sources *sourceSync
	updates updateCheck
	drafts  draftStore
	// ListenAddr is the address that the app listens on
	ListenAddr string
	// Users are the users whose tasks /status checks
	Users  []string
	status statusCache
	// Installed tells that this program was set up with "service install"
	Installed bool
}

const faviconSVG = `<?xml version="1.0" encoding="UTF-8"?>
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64">
  <rect rx="12" width="64" height="64" fill="#0366d6"/>
  <path d="M26 44L14 32l4-4 8 8 20-20 4 4-24 24z" fill="#fff"/>
  <!-- simple checkmark in a rounded square -->
 </svg>`

func NewServer(userStore auth.UserStore) *Server {
	return NewServerWithConfig(userStore, config.Default())
}

func NewServerWithConfig(userStore auth.UserStore, cfg *config.Config) *Server {
	s := &Server{userStore: userStore, cfg: cfg, uiCfg: cfg.UI, syncs: map[string]*syncState{}, syncDelay: syncDelay}
	s.ListenAddr = cfg.Listen
	s.loginDelay = time.Second
	s.updates.url = releasesURL
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		panic(err) // the system has no secure random numbers
	}
	s.sessions = &auth.Sessions{Key: key, Store: userStore}
	s.runner = dstask.NewRunner(cfg)
	s.mux = http.NewServeMux()
	s.cmdStore = ui.NewCommandLogStore(cfg.UI.CommandLogMax)

	// Templates: register helpers (e.g., split, linkifyURLs, renderMarkdown)
	baseTpl := template.New("layout").Funcs(template.FuncMap{
		"split":          func(s, sep string) []string { return strings.Split(s, sep) },
		"linkifyURLs":    linkifyURLs,
		"renderMarkdown": renderMarkdown,
		"summaryHTML":    summaryHTML,
		"projectOp":      projectOperator,
		"listURL":        listURL,
		"navMore":        navMore,
		"navPhone":       navPhone,
		"duration":       formatDuration,
		"isLong":         s.isLong,
		"updateInfo":     s.updateInfo,
		"currentUser":    func() string { return "" }, // see page
	})
	template.Must(baseTpl.New("updateNotice").Parse(updateNotice))
	template.Must(baseTpl.New("phases").Parse(phasesTemplate))
	template.Must(baseTpl.New("taskTime").Parse(taskTimeTemplate))
	template.Must(baseTpl.New("musicFields").Parse(musicFieldsTemplate))
	s.layoutTpl = template.Must(baseTpl.Parse(`<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>dstask</title><link rel="icon" href="/favicon.svg" type="image/svg+xml">
<style>
` + themeCSS + `body{background:var(--bg);color:var(--fg);font-family:system-ui,-apple-system,Segoe UI,Roboto,Ubuntu,Helvetica,Arial,sans-serif;margin:16px;padding-bottom:80px}
nav a{padding:6px 10px; text-decoration:none; color:var(--link); border-radius:4px}
nav a.active{background:var(--accent);color:#fff}
nav{display:flex;flex-wrap:wrap;align-items:center;gap:4px 5px;margin-bottom:12px}
.cmdlog{margin-top:16px;border-top:1px solid var(--border);padding-top:8px}
.cmdlog .hdr{display:flex;justify-content:space-between;align-items:center}
.cmdlog pre{background:var(--bg);border:1px solid var(--border);padding:8px;max-height:160px;overflow:auto}
.cmdlog .ts{color:var(--muted)}
.cmdlog .cmd{color:var(--fg);font-weight:600}
.cmdlog .ctx{color:var(--fg);font-weight:600}
table{border-collapse:collapse;width:100%}
table[border],table[border] th,table[border] td{border:1px solid var(--border)}
form > div{margin:8px 0}
thead th{position:sticky;top:0;background:var(--subtle);border-bottom:1px solid var(--border)}
tbody tr:nth-child(even){background:var(--stripe)}
.table-mono, .table-mono th, .table-mono td, table, th, td {font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, "Liberation Mono", "Courier New", monospace}
table, th, td, table pre {font-size:13px}
.badge{display:inline-block;padding:2px 6px;border-radius:12px;font-size:inherit;line-height:1}
.running{color:var(--muted);font-size:12px;white-space:nowrap}
.long{color:var(--yellowfg);background:var(--yellow);font-weight:600}
.badge.status.active{background:var(--green);color:var(--greenfg)}
.badge.status.pending{background:var(--indigo);color:var(--indigofg)}
.badge.status.paused{background:var(--yellow);color:var(--yellowfg)}
.badge.status.resolved{background:var(--grey);color:var(--greyfg)}
.badge.prio{background:var(--indigo);color:var(--indigofg)}
.badge.prio.P0{background:var(--red);color:var(--redfg)}
.badge.prio.P1{background:var(--orange);color:var(--orangefg)}
.badge.prio.P2{background:var(--blue);color:var(--bluefg)}
.badge.prio.P3{background:var(--grey);color:var(--greyfg)}
.pill{display:inline-block;padding:2px 6px;border-radius:999px;background:var(--grey);color:var(--greyfg);margin-right:6px;font-size:inherit}
.due.overdue{color:var(--redfg);font-weight:600}
a.pill,a.filter,a.task{color:inherit;text-decoration:none}
a.pill{color:var(--greyfg)}
a.pill:hover,a.filter:hover,a.task:hover{text-decoration:underline}
.flash{margin:10px 0;padding:8px 12px;border:1px solid var(--border);border-left-width:4px;border-radius:4px;background:var(--subtle);white-space:pre-wrap}
.flash .offer{white-space:nowrap;margin-left:12px}
.flash .offer form{display:inline;margin:0 8px 0 0}
.flash.success{background:var(--green);border-color:var(--greenline);color:var(--greenfg)}
.flash.error{background:var(--red);border-color:var(--redline);color:var(--redfg)}
.flash.warning{background:var(--yellow);border-color:var(--yellowline);color:var(--yellowfg)}
.context{margin-bottom:8px;padding:6px 12px;background:var(--indigo);border-radius:4px;color:var(--indigofg)}
.context form{display:inline;margin-left:8px}
.actions{display:flex;gap:4px;align-items:center;white-space:nowrap}
.actions form{margin:0}
nav a.new{border:1px solid var(--link)}
nav .undo{background:#f59e0b;color:#fff;border:none;padding:6px 10px;border-radius:4px;cursor:pointer;font:inherit}
nav .menu summary{padding:6px 10px;border:none;background:none;color:var(--link);border-radius:4px}
nav .menu summary.active{background:var(--accent);color:#fff}
nav .menu .items{right:auto;left:0}
nav .menu .items a.active{background:var(--accent);color:#fff}
fieldset,details.music{margin-top:12px}
details.music summary{cursor:pointer}
details.music > div{margin:6px 0 0 16px}
.results{max-height:160px;overflow:auto;margin:6px 0 0 16px;padding:6px 6px 6px 24px;border:1px solid var(--border)}
.results:empty{display:none}
.help{max-width:800px;line-height:1.5}
.help h3{margin:28px 0 8px;scroll-margin-top:12px}
.help li{margin:4px 0}
.help code{background:var(--subtle);padding:2px 4px;border-radius:3px}
.batch-edit:not([hidden]){display:flex;flex-wrap:wrap;gap:6px 12px;align-items:center;margin:8px 0}
.stations{list-style:none;display:flex;flex-wrap:wrap;gap:6px;max-height:160px;overflow:auto;margin:6px 0;padding:0}
.stations li{display:flex;max-width:100%;border:1px solid var(--border);border-radius:6px;overflow:hidden}
.stations button{border:none;background:none;color:inherit;font:inherit;cursor:pointer;padding:4px 8px}
.stations .station{overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.stations .station[aria-pressed="true"]{font-weight:bold;text-decoration:underline}
.stations .forget{border-left:1px solid var(--border)}
.results li{cursor:pointer}
#music-player{position:fixed;right:16px;bottom:16px;z-index:9000;display:flex;gap:6px;align-items:center;max-width:calc(100vw - 32px);box-sizing:border-box;padding:8px;background:var(--bg);border:1px solid var(--border);border-radius:6px;box-shadow:0 8px 24px var(--shadow)}
#music-player[hidden]{display:none}
#mp-vol{width:100px}
#mp-label{font-size:12px;color:var(--muted);max-width:260px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
#page[aria-busy="true"]{opacity:.6}
.menu{position:relative}
.play-station{padding:0 2px;border:none;background:none;font:inherit;cursor:pointer}
.menu summary{cursor:pointer;list-style:none;padding:1px 8px;border:1px solid var(--border);border-radius:3px;background:var(--subtle);color:var(--fg)}
.menu summary::-webkit-details-marker{display:none}
.menu .items{position:absolute;right:0;top:calc(100% + 2px);z-index:10000;display:flex;flex-direction:column;min-width:130px;padding:4px;background:var(--bg);border:1px solid var(--border);border-radius:6px;box-shadow:0 8px 24px var(--shadow)}
.menu .items button,.menu .items a{display:block;box-sizing:border-box;width:100%;padding:6px 8px;border:none;background:none;color:var(--fg);font:inherit;text-align:left;text-decoration:none;cursor:pointer}
.menu .items button:hover,.menu .items a:hover{background:var(--subtle)}
.menu .items .danger{color:var(--redfg)}
th.act{width:150px}
.notes-content{padding:12px;background:var(--subtle);border-left:3px solid var(--accent);font-size:14px;line-height:1.6}
.notes-content h1,.notes-content h2,.notes-content h3,.notes-content h4,.notes-content h5,.notes-content h6{margin-top:12px;margin-bottom:8px;font-weight:600}
.notes-content h1{font-size:1.5em}
.notes-content h2{font-size:1.3em}
.notes-content h3{font-size:1.1em}
.notes-content p{margin:8px 0}
.notes-content pre{background:var(--bg);border:1px solid var(--border);padding:8px;overflow-x:auto;border-radius:3px}
.notes-content code{background:var(--subtle);padding:2px 4px;border-radius:3px;font-family:ui-monospace,SFMono-Regular,Menlo,Monaco,Consolas,"Liberation Mono","Courier New",monospace;font-size:0.9em}
.notes-content pre code{background:transparent;padding:0}
.notes-content ul,.notes-content ol{margin-left:20px;margin-top:8px;margin-bottom:8px}
.notes-content li{margin:4px 0}
.notes-content blockquote{border-left:3px solid var(--border);padding-left:12px;margin:8px 0;color:var(--muted)}
.notes-content a{color:var(--link);text-decoration:none}
.notes-content a:hover{text-decoration:underline}
.notes-content table{border-collapse:collapse;width:100%;margin:8px 0}
.notes-content table th,.notes-content table td{border:1px solid var(--border);padding:6px}
.notes-content table th{background:var(--subtle);font-weight:600}
.hovercard{display:inline-block;position:relative}
.hovercard .label{cursor:help;padding:0 2px}
.hovercard .card{display:none;position:absolute;top:1.2em;left:0;z-index:9999;background:var(--bg);border:1px solid var(--border);box-shadow:0 8px 24px var(--shadow);border-radius:6px;box-sizing:border-box;width:max-content;max-width:min(90vw,520px);max-height:50vh;overflow:auto;overflow-wrap:break-word;padding:8px}
.hovercard:hover .card{display:block}
.phone{display:none}
` + phoneCSS + `</style>
</head><body>
<script>
// Keep at most one menu open, and close it with a click elsewhere or Escape
(function(){
  function closeMenus(except){
    document.querySelectorAll('details.menu[open]').forEach(function(d){ if (d !== except) { d.open = false; } });
  }
  document.addEventListener('click', function(e){ closeMenus(e.target.closest('details.menu')); });
  document.addEventListener('keydown', function(e){ if (e.key === 'Escape') { closeMenus(null); } });
})();
// Keeps the notes popup inside the window
document.addEventListener('mouseover', function(e){
  const hover = e.target.closest('.hovercard');
  if(!hover) return;
  const card = hover.querySelector('.card');
  card.style.left = '0';
  const over = card.getBoundingClientRect().right + 8 - document.documentElement.clientWidth;
  if(over > 0) card.style.left = -over + 'px';
});
</script>
<div id="music-player" hidden>
  <button type="button" id="mp-play" title="Play/Pause">▶️</button>
  <button type="button" id="mp-mute" title="Mute">🔊</button>
  <input id="mp-vol" type="range" min="0" max="1" step="0.01" value="0.8" aria-label="Volume"/>
  <span id="mp-label"></span>
</div>
<script>
(function(){
  const audio = new Audio();
  audio.preload = 'auto';
  let current = null;
  const log = (...a)=>{ try{ console.log('[music]', ...a); } catch(e){} };
  const elPlay  = document.getElementById('mp-play');
  const elMute  = document.getElementById('mp-mute');
  const elVol   = document.getElementById('mp-vol');
  const elPlayer = document.getElementById('music-player');
  const elLabel = document.getElementById('mp-label');
  // The player is only visible if there is something to play
  function setLabel(text){
    elLabel.textContent = text;
    elLabel.title = text;
    elPlayer.hidden = !text;
  }
  let persistCurrent = function(){ /* noop until stream active */ };

  function clampVolume(v){
    if (typeof v !== 'number' || isNaN(v)) { return null; }
    if (v < 0) v = 0;
    if (v > 1) v = 1;
    return v;
  }

  function volumeStorageKey(id){
    if (id) return 'dstask-music-vol:'+id;
    if (current && current.url) return 'dstask-music-url:'+current.url;
    return 'dstask-music-default';
  }

  function mutedStorageKey(id){
    return volumeStorageKey(id)+':muted';
  }

  function applyVolume(v, reason){
    const cv = clampVolume(typeof v === 'string' ? parseFloat(v) : v);
    if (cv === null) return;
    audio.volume = cv;
    if (elVol) { elVol.value = cv.toFixed(2); }
    if (current) {
      current.volume = cv;
      try { localStorage.setItem(volumeStorageKey(current.id), String(cv)); } catch(_){ }
    }
    log('volume applied', cv, reason||'');
  }

  function applyMuted(val){
    if (typeof val === 'boolean') {
      audio.muted = val;
      if (current) {
        current.muted = val;
        try { localStorage.setItem(mutedStorageKey(current.id), val ? '1' : '0'); } catch(_){ }
      }
      log('muted applied', val);
    }
  }

  function applyStoredMuted(id){
    try {
      const storedMuted = localStorage.getItem(mutedStorageKey(id));
      if (storedMuted != null) {
        applyMuted(storedMuted === '1');
        return true;
      }
    } catch(_){ }
    return false;
  }

  // Every page has its own player: remember the station of this browser tab, so
  // that it continues on the next page. A paused one can be resumed there.
  const tabKey = 'dstask-music-tab';
  function remember(playing){
    if (!current) return;
    try { sessionStorage.setItem(tabKey, JSON.stringify({ name: current.name, url: current.url, id: current.id, playing: playing })); } catch(_){ }
  }
  let offered = null; // station of a running task, played on click
  function remembered(){
    try { return JSON.parse(sessionStorage.getItem(tabKey)); } catch(_){ return null; }
  }

  try {
    const baseVol = localStorage.getItem(volumeStorageKey(''));
    if (baseVol != null) {
      applyVolume(baseVol, 'init');
    } else if (elVol) {
      elVol.value = parseFloat(elVol.value || '0.8').toFixed(2);
    }
  } catch(_){ }

  // Browsers may block sound until the user has interacted with the page
  function startPlaying(){
    audio.play().catch(err=>{
      log('play() failed', err);
      if (current && err.name === 'NotAllowedError') setLabel((current.name||current.url) + ' (click ▶️ to play)');
    });
  }

  function setSrcAndPlay(name, url, opts){
    opts = opts || {};
    const orig = url;
    current = {type:'radio', name, url, id: opts.id||'', volume: opts.vol, muted: opts.muted};
    setLabel(name || url);
    // Immer über Proxy (mit Referer & Cache-Buster), da Quelle sonst 401/CORS liefern kann
    try {
      // best-guess Referer je nach Stream-Host
      let upstream;
      try { upstream = new URL(orig); } catch(_) {}
      let refererStr = ''; // the address of this app is nobody else's business
      if (upstream && /(^|\.)rndfnk\.com$/i.test(upstream.hostname)) {
        refererStr = 'https://www.deutschlandfunk.de/';
      }
      url = '/music/proxy?url=' + encodeURIComponent(orig) + (refererStr ? '&referer=' + encodeURIComponent(refererStr) : '') + '&_ts=' + Date.now();
    } catch(e) { /* ignore */ }
    current.direct = orig;
    log('set src', url);
    try { audio.pause(); } catch(e){}
    audio.src = url;
    // helper to persist current settings for this task
    persistCurrent = (reason)=>{
      if (!(current && current.id)) {
        log('persist skip', reason, 'no current id');
        return;
      }
      const payload = { type: 'radio', name: current.name||'', url: current.url||'', volume: (typeof audio.volume==='number'?audio.volume:undefined), muted: !!audio.muted };
      log('persist', reason, 'id=', current.id, payload);
      fetch('/music/tasks/' + encodeURIComponent(current.id), { method: 'PUT', headers: { 'Content-Type': 'application/json' }, credentials: 'same-origin', body: JSON.stringify(payload) })
        .then(()=>{
          log('persist ok');
          if (current) {
            if (typeof payload.volume === 'number') {
              current.volume = payload.volume;
              try { localStorage.setItem(volumeStorageKey(current.id), String(payload.volume)); } catch(_){ }
            }
            current.muted = !!payload.muted;
            try { localStorage.setItem(mutedStorageKey(current.id), payload.muted ? '1' : '0'); } catch(_){ }
          }
        })
        .catch(e=>log('persist failed', e));
    };

    // apply persisted volume/muted if provided
    let appliedVolume = false;
    if (typeof current.volume === 'number' && !isNaN(current.volume)) {
      applyVolume(current.volume, 'opts');
      appliedVolume = true;
    }
    if (!appliedVolume) {
      try {
        const stored = localStorage.getItem(volumeStorageKey(current.id));
        if (stored != null) {
          applyVolume(stored, 'localStorage');
          appliedVolume = true;
        }
      } catch(_){ }
    }
    if (!appliedVolume && current && current.id) {
      fetch('/music/tasks/' + encodeURIComponent(current.id), { credentials: 'same-origin' })
        .then(res=>{ if (!res.ok) throw new Error('status '+res.status); return res.json(); })
        .then(data=>{
          if (!(current && data && current.id === data.id)) return;
          if (typeof data.volume === 'number') {
            applyVolume(data.volume, 'fetch');
          }
          if (typeof data.muted === 'boolean') {
            applyMuted(data.muted);
          } else {
            applyStoredMuted(current.id);
          }
        })
        .catch(err=>log('volume fetch failed', err));
    }
    if (typeof current.muted !== 'boolean' && current) {
      applyStoredMuted(current.id);
    }
    if (typeof current.muted === 'boolean') {
      applyMuted(current.muted);
    }
    audio.load();
    // persist initial application so it's stored even ohne Slider-Interaktion
    persistCurrent('onStart');
    startPlaying();
    // watchdog: if stuck in waiting, retry once
    let checks = 0;
    const iv = setInterval(()=>{
      checks++;
      log('state', 'network=', audio.networkState, 'ready=', audio.readyState);
      if (!audio.paused && audio.readyState >= 3) { // HAVE_FUTURE_DATA
        clearInterval(iv)
        return;
      }
      if (checks === 6 && audio.readyState < 2) { // after ~3s
        log('retry load() after waiting…');
        try { audio.load(); audio.play().catch(()=>{}); } catch(e){}
        clearInterval(iv);
      }
    }, 500);
  }

  // Controls
  elPlay && elPlay.addEventListener('click', ()=>{
    const next = current ? null : (remembered() || offered);
    if (next) { log('resume click'); setSrcAndPlay(next.name, next.url, { id: next.id }); }
    else if (audio.paused) { log('play click'); audio.play().catch(e=>log('play rejected', e)); }
    else { log('pause click'); audio.pause(); remember(false); }
  });
  elMute && elMute.addEventListener('click', ()=>{ audio.muted = !audio.muted; log('mute', audio.muted); persistCurrent('muteClick'); });
  let volSaveTimer = null;
  function onVolumeInput(){ const v = parseFloat(elVol.value||'0.8');
    applyVolume(v, 'slider');
    log('volume', v);
    if (volSaveTimer) clearTimeout(volSaveTimer);
    volSaveTimer = setTimeout(()=>{ persistCurrent('volumeChange'); }, 300);
  }
  elVol && elVol.addEventListener('input', onVolumeInput);
  elVol && elVol.addEventListener('change', onVolumeInput);

  // Media events
  audio.addEventListener('play',    ()=>{ log('event: play'); elPlay.textContent = '⏸️'; });
  audio.addEventListener('pause',   ()=>{ log('event: pause'); elPlay.textContent = '▶️'; });
  audio.addEventListener('canplay', ()=>{ log('event: canplay'); if (audio.paused) { audio.play().catch(()=>{}); } });
  audio.addEventListener('playing', ()=>{
    log('event: playing');
    if (current) setLabel(current.name || current.url);
    remember(true);
  });
  audio.addEventListener('waiting', ()=>{ log('event: waiting'); /* try nudging play */ if (audio.src) { audio.play().catch(()=>{}); } });
  audio.addEventListener('stalled', ()=>log('event: stalled'));
  audio.addEventListener('error',   ()=>{ const e=audio.error; log('event: error', e && (e.code+':'+e.message));
    if (current && current.direct) {
      // The proxy cannot play every station, e.g. because of unusual headers
      const direct = current.direct;
      current.direct = '';
      log('retry without proxy', direct);
      audio.src = direct;
      startPlaying();
      return;
    }
    if (current) setLabel((current.name||current.url) + ' (not available)'); });
  audio.addEventListener('volumechange', ()=>{
    elMute.textContent = audio.muted ? '🔇' : '🔊';
    if (!current) return;
    try { localStorage.setItem(volumeStorageKey(current.id), String(audio.volume)); } catch(_){ }
    try { localStorage.setItem(mutedStorageKey(current.id), audio.muted ? '1' : '0'); } catch(_){ }
  });

  // API for server-driven start/stop
  window.dstaskMusic = {
    isPlaying: ()=> !!current && !audio.paused,
    playRadio: (name, url, opts)=>{
      if (current && current.url === url && !audio.paused) {
        // Already playing, e.g. for another task: do not interrupt it
        current.id = (opts && opts.id) || '';
        current.name = name;
        setLabel(name || url);
        remember(true);
        return;
      }
      setSrcAndPlay(name, url, opts);
    },
    // ids: tasks that were stopped; the station of another task keeps playing
    stop: (ids)=>{
      if (ids && current && current.id && ids.indexOf(current.id) < 0) return;
      log('stop');
      audio.pause(); audio.removeAttribute('src'); audio.load();
      current = null; persistCurrent = function(){};
      setLabel('');
      try { sessionStorage.removeItem(tabKey); } catch(_){ }
    },
    setVolume: (v)=>{ applyVolume(parseFloat(v), 'api'); log('set volume', v); }
  };

  document.addEventListener('click', e=>{
    const b = e.target.closest('.play-station');
    if (b) setSrcAndPlay(b.dataset.name, b.dataset.url, { id: b.dataset.id, vol: parseFloat(b.dataset.vol), muted: b.dataset.muted === 'true' });
  });

  const last = remembered();
  // v0.4.1 and older remembered the number of the task instead of its UUID
  if (last && last.id && !last.id.includes('-')) last.id = '';
  if (last && last.url) {
    if (last.playing) { setSrcAndPlay(last.name, last.url, { id: last.id }); }
    else { setLabel((last.name||last.url) + ' (paused)'); }
  } else {
    fetch('/music/active', { credentials: 'same-origin' })
      .then(res=>res.status === 200 ? res.json() : null)
      .then(station=>{
        if (!station || current) return;
        offered = station;
        setLabel((station.name||station.url) + ' (click ▶️ to play)');
      })
      .catch(err=>log('active station failed', err));
  }
})();
</script>
<script>
// Starts or stops the music if the message of the page contains a music token
function dstaskFlash(){
  // The message has been shown; do not repeat it on the next page
  document.cookie = 'flash=; Max-Age=0; path=/';
  const el = document.querySelector('.flash');
  if (!el) return;
  // The token ends at the first newline; the visible message follows
  const [head, ...fields] = el.textContent.split('\n')[0].split('|');
  const opts = {};
  let url = '';
  if (head.startsWith('__MUSIC_START__')) url = fields.shift() || '';
  fields.forEach(f=>{ const [k, v] = f.split('='); opts[k] = v; });
  if (url) {
    window.dstaskMusic.playRadio(head.slice('__MUSIC_START__'.length), url, { id: opts.id, vol: parseFloat(opts.vol), muted: opts.muted === '1' });
  } else if (head === '__MUSIC_STOP__') {
    window.dstaskMusic.stop(opts.id ? opts.id.split(',') : null);
  }
}
</script>
<script>` + navigationScript + `</script>
<div id="page">
<nav>
  <a href="/" class="{{if eq .Active "home"}}active{{end}}">Home</a>
  <a href="/next?html=1" class="{{if eq .Active "next"}}active{{end}}">Next</a>
  <a href="/open?html=1" class="{{if eq .Active "open"}}active{{end}}">Open</a>
  <a href="/active?html=1" class="{{if eq .Active "active"}}active{{end}}">Active</a>
  <a href="/paused?html=1" class="wide {{if eq .Active "paused"}}active{{end}}">Paused</a>
  <a href="/resolved?html=1" class="wide {{if eq .Active "resolved"}}active{{end}}">Resolved</a>
  <a href="/tags" class="wide {{if eq .Active "tags"}}active{{end}}">Tags</a>
  <a href="/projects" class="wide {{if eq .Active "projects"}}active{{end}}">Projects</a>
  <details class="menu"><summary class="{{if navMore .Active}}active{{else if navPhone .Active}}active-phone{{end}}">{{with navMore .Active}}<span class="wide">{{.}}</span><span class="phone">More</span>{{else}}More{{end}} ▾</summary><div class="items">
    <a href="/paused?html=1" class="phone {{if eq .Active "paused"}}active{{end}}">Paused</a>
    <a href="/resolved?html=1" class="phone {{if eq .Active "resolved"}}active{{end}}">Resolved</a>
    <a href="/tags" class="phone {{if eq .Active "tags"}}active{{end}}">Tags</a>
    <a href="/projects" class="phone {{if eq .Active "projects"}}active{{end}}">Projects</a>
    <a href="/unorganised?html=1" class="{{if eq .Active "unorganised"}}active{{end}}" title="Tasks without tags and project, in any context">Unorganised</a>
    <a href="/templates" class="{{if eq .Active "templates"}}active{{end}}">Templates</a>
    <a href="/context" class="{{if eq .Active "context"}}active{{end}}">Context</a>
    <a href="/history" class="{{if eq .Active "history"}}active{{end}}">History</a>
    <a href="/time" class="{{if eq .Active "time"}}active{{end}}" title="How long your tasks were active">Time</a>
    <a href="/sources" class="{{if eq .Active "sources"}}active{{end}}" title="Import issues from GitHub and other services">Sources</a>
    <a href="/now" target="_blank" title="Active and next tasks, for a phone or tablet">Second screen</a>
    <a href="/connect" class="{{if eq .Active "connect"}}active{{end}}">Connect phone</a>
    <a href="/help" class="{{if eq .Active "help"}}active{{end}}">Help</a>
    <a href="/version" class="{{if eq .Active "version"}}active{{end}}">Version{{if updateInfo.Newer}} (update){{end}}</a>
    <form method="post" action="/logout" target="_self" onsubmit="dstaskMusic.stop()"><input type="hidden" name="next" value="/"><button type="submit">Log out ({{currentUser}})</button></form>
  </div></details>
  <a href="/tasks/new" class="new {{if eq .Active "new"}}active{{end}}">+ New task</a>
  <form method="post" action="/undo" style="margin:0;">
    <button type="submit" class="undo" title="Undo the last change">Undo</button>
  </form>
</nav>
{{ if .Flash }}<div class="flash {{.Flash.Type}}" role="status">{{ with .Flash.MusicToken }}<span hidden>{{.}}
</span>{{ end }}{{.Flash.Message}}{{ with .Flash.Task }}<span class="offer"><form method="post" action="/tasks/{{.}}/start"><button type="submit" title="Mark task as active">Start</button></form> <a href="/tasks/{{.}}/edit">Open</a></span>{{ end }}</div>{{ end }}
{{ template "content" . }}
{{ if .ShowCmdLog }}
<div class="cmdlog">
  <div class="hdr">
    <strong>Recent dstask commands</strong>
    <div>
      <a href="/__cmdlog?show=0&return={{.ReturnURL}}">Hide</a>
      {{if .CanShowMore}} | <a href="{{.MoreURL}}">Show more</a>{{end}}
    </div>
  </div>
  <pre>{{range .CmdEntries}}<span class="ts">{{.When}}</span> — <span class="ctx">{{.Context}}:</span> <span class="cmd">dstask {{.Args}}</span>
{{end}}</pre>
</div>
{{ else }}
<div class="cmdlog">
  <a href="/__cmdlog?show=1&return={{.ReturnURL}}">Show recent dstask commands</a>
</div>
{{ end }}
<script>dstaskFlash();</script>
</div>
</body></html>`))

	s.routes()
	return s
}

func (s *Server) routes() {
	// Favicon
	s.mux.HandleFunc("/favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/favicon.svg", http.StatusMovedPermanently)
	})
	// Music: search proxy to Radio Browser
	s.mux.HandleFunc("/music/search", func(w http.ResponseWriter, r *http.Request) {
		q := strings.TrimSpace(r.URL.Query().Get("q"))
		if q == "" {
			http.Error(w, "missing q", http.StatusBadRequest)
			return
		}
		u := &url.URL{Scheme: "https", Host: "de2.api.radio-browser.info", Path: "/json/stations/search"}
		params := url.Values{}
		params.Set("name", q)
		params.Set("limit", "20")
		u.RawQuery = params.Encode()
		req, _ := http.NewRequest(http.MethodGet, u.String(), nil)
		req.Header.Set("User-Agent", "dstask-web/"+version.Version)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			http.Error(w, "radio browser error", http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = io.Copy(w, resp.Body)
	})
	// TODO(music): Lokale MP3-Wiedergabe später reaktivieren. Routen vorübergehend deaktiviert.
	/*
		// Music: playlist (M3U) for folder under user's HOME/.dstask scope
		s.mux.HandleFunc("/music/playlist", func(w http.ResponseWriter, r *http.Request) {
			...
		})
		// Minimal file serving for audio under HOME/.dstask
		s.mux.HandleFunc("/music/file", func(w http.ResponseWriter, r *http.Request) {
			...
		})
	*/

	// Simple streaming proxy to improve compatibility (e.g., AAC/MP3/ICY/CORS)
	s.mux.HandleFunc("/music/proxy", func(w http.ResponseWriter, r *http.Request) {
		if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
			http.Error(w, "only for the player of this app", http.StatusForbidden)
			return
		}
		// Robust extraction of the upstream URL: prefer full RawQuery tail after 'url='
		// This handles unencoded '&' inside the upstream URL parameters (token/sid/etc.).
		rq := r.URL.RawQuery
		raw := strings.TrimSpace(r.URL.Query().Get("url"))
		// If RawQuery tail was used previously, it may have included '&referer=' or other proxy params.
		// Prefer the explicit query param value; only fall back if empty.
		if raw == "" {
			if i := strings.Index(rq, "url="); i >= 0 {
				cand := rq[i+4:]
				// Trim at next '&' to avoid appending proxy params like '&referer=' or '&_ts='
				if j := strings.IndexByte(cand, '&'); j >= 0 {
					cand = cand[:j]
				}
				if d, err := url.QueryUnescape(cand); err == nil && d != "" {
					cand = d
				}
				raw = strings.TrimSpace(cand)
			}
		}
		if raw == "" {
			http.Error(w, "missing url", http.StatusBadRequest)
			return
		}
		// sanitize accidental token tailings (e.g., "|id=1" appended) from client flash parsing
		if k := strings.Index(raw, "|"); k >= 0 {
			raw = raw[:k]
		}
		if k := strings.Index(raw, "/id="); k >= 0 {
			raw = raw[:k]
		}
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			http.Error(w, "invalid url", http.StatusBadRequest)
			return
		}
		applog.Infof("/music/proxy fetch %s", raw)
		req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, raw, nil)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		// Generic UA
		req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; dstask-web)")
		req.Header.Set("Accept", "audio/*, */*;q=0.5")
		req.Header.Set("Cache-Control", "no-cache")
		req.Header.Set("Pragma", "no-cache")
		req.Header.Set("Accept-Encoding", "identity")
		if al := r.Header.Get("Accept-Language"); al != "" {
			req.Header.Set("Accept-Language", al)
		}
		if ua := r.Header.Get("User-Agent"); ua != "" {
			req.Header.Set("User-Agent", ua)
		}
		// try to preserve client IP for geo/token backends
		if xffVal := r.Header.Get("X-Forwarded-For"); xffVal != "" {
			req.Header.Set("X-Forwarded-For", xffVal)
		} else {
			host := r.RemoteAddr
			if i := strings.LastIndex(host, ":"); i > 0 {
				host = host[:i]
			}
			req.Header.Set("X-Forwarded-For", host)
		}
		// Optional Referer passthrough for token-gated streams
		referer := strings.TrimSpace(r.URL.Query().Get("referer"))
		if referer == "" {
			// Also try to extract from RawQuery if provided without encoding
			rq := r.URL.RawQuery
			if j := strings.Index(rq, "referer="); j >= 0 {
				ref := rq[j+8:]
				if d, err := url.QueryUnescape(ref); err == nil && d != "" {
					referer = d
				} else {
					referer = ref
				}
			}
		}
		if referer != "" {
			req.Header.Set("Referer", referer)
		}

		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()

		ct, ok := streamType(resp.Header.Get("Content-Type"), u.Path)
		if !ok {
			applog.Warnf("/music/proxy refused %s: content type %q", raw, resp.Header.Get("Content-Type"))
			http.Error(w, "this address is not an audio stream", http.StatusBadGateway)
			return
		}

		// Response-Header setzen; Content-Length entfernen, damit Chunked-Streaming genutzt wird
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Content-Security-Policy", "sandbox") // never run anything from there
		if v := resp.Header.Get("Ice-Audio-Info"); v != "" {
			w.Header().Set("Ice-Audio-Info", v)
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Connection", "keep-alive")
		w.Header().Del("Content-Length")
		w.WriteHeader(resp.StatusCode)

		// Chunked stream mit periodischem Flush
		var total int64
		if f, ok := w.(http.Flusher); ok {
			buf := make([]byte, 32*1024)
			bw := bufio.NewWriterSize(w, 64*1024)
			lastFlush := time.Now()
			bytesSinceFlush := 0
			for {
				n, er := resp.Body.Read(buf)
				if n > 0 {
					total += int64(n)
					if _, ew := bw.Write(buf[:n]); ew != nil {
						applog.Warnf("/music/proxy write error: %v (bytes_sent=%d)", ew, total)
						return
					}
					bytesSinceFlush += n
					if bytesSinceFlush >= 128*1024 || time.Since(lastFlush) >= 300*time.Millisecond {
						if err := bw.Flush(); err != nil {
							applog.Warnf("/music/proxy buffer flush error: %v (bytes_sent=%d)", err, total)
							return
						}
						f.Flush()
						bytesSinceFlush = 0
						lastFlush = time.Now()
					}
				}
				if er != nil {
					if er != io.EOF {
						applog.Warnf("/music/proxy stream error: %v (bytes_sent=%d)", er, total)
					}
					break
				}
			}
			if err := bw.Flush(); err != nil {
				applog.Warnf("/music/proxy final flush error: %v (bytes_sent=%d)", err, total)
			} else {
				f.Flush()
			}
		} else {
			n, err := io.Copy(w, resp.Body)
			total = n
			if err != nil {
				applog.Warnf("/music/proxy stream error: %v (bytes_sent=%d)", err, total)
			}
		}

		applog.Infof("/music/proxy done %s status=%d bytes_sent=%d", raw, resp.StatusCode, total)
	})
	// Batch actions
	s.mux.HandleFunc("/tasks/batch", s.batchHandler)
	// Toggle command log visibility via cookie
	s.mux.HandleFunc("/__cmdlog", func(w http.ResponseWriter, r *http.Request) {
		show := r.URL.Query().Get("show")
		ret := r.URL.Query().Get("return")
		if show == "0" {
			http.SetCookie(w, &http.Cookie{Name: "cmdlog", Value: "off", Path: "/", MaxAge: 86400 * 365, HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: auth.IsHTTPS(r)})
		} else if show == "1" {
			http.SetCookie(w, &http.Cookie{Name: "cmdlog", Value: "on", Path: "/", MaxAge: 86400 * 365, HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: auth.IsHTTPS(r)})
		}
		http.Redirect(w, r, localURL(r, ret, "/"), http.StatusSeeOther)
	})
	s.mux.HandleFunc("/status", s.handleStatus)
	s.mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok"))
	})
	// Music map CRUD
	s.mux.HandleFunc("/music/map", func(w http.ResponseWriter, r *http.Request) {
		username, _ := auth.UsernameFromRequest(r)
		switch r.Method {
		case http.MethodGet:
			m, err := s.loadMusic(username)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			writeJSON(w, m)
		case http.MethodPut:
			var m music.Map
			if err := jsonNewDecoder(r).Decode(&m); err != nil {
				http.Error(w, "invalid json", http.StatusBadRequest)
				return
			}
			if m.Version == 0 {
				m.Version = music.Version
			}
			if m.Tasks == nil {
				m.Tasks = map[string]music.TaskMusic{}
			}
			err := s.updateMusic(username, func(current *music.Map) bool {
				*current = m
				return true
			})
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			s.autoSync(username)
			writeJSON(w, map[string]any{"ok": true})
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})
	s.mux.HandleFunc("/music/active", s.handleActiveMusic)
	s.mux.HandleFunc("/music/stations/forget", s.handleForgetStation)
	s.mux.HandleFunc("/music/tasks/", func(w http.ResponseWriter, r *http.Request) {
		username, _ := auth.UsernameFromRequest(r)
		id := strings.TrimPrefix(r.URL.Path, "/music/tasks/")
		if id == "" {
			http.Error(w, "missing id", http.StatusBadRequest)
			return
		}
		uuid := s.taskUUID(username, id)
		if uuid == "" {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		switch r.Method {
		case http.MethodGet:
			m, err := s.loadMusic(username)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			tm, ok := m.Tasks[uuid]
			if !ok {
				http.Error(w, "not found", http.StatusNotFound)
				return
			}
			writeJSON(w, map[string]any{
				"id":     id,
				"type":   tm.Type,
				"name":   tm.Name,
				"url":    tm.URL,
				"path":   tm.Path,
				"volume": tm.Volume,
				"muted":  tm.Muted,
			})
		case http.MethodPut:
			var tm music.TaskMusic
			if err := jsonNewDecoder(r).Decode(&tm); err != nil {
				http.Error(w, "invalid json", http.StatusBadRequest)
				return
			}
			err := s.updateMusic(username, func(m *music.Map) bool {
				// The player also sends its state when it starts
				changed := m.Tasks[uuid] != tm
				m.Tasks[uuid] = tm
				return changed
			})
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			s.autoSync(username)
			writeJSON(w, map[string]any{"ok": true})
		case http.MethodDelete:
			err := s.updateMusic(username, func(m *music.Map) bool {
				delete(m.Tasks, uuid)
				return true
			})
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			s.autoSync(username)
			writeJSON(w, map[string]any{"ok": true})
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})

	s.mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		t := s.page(r)
		_, _ = t.New("content").Parse(`<h1>dstask Web UI</h1><p>Signed in as: {{.User}}</p>
{{template "updateNotice" .}}
{{if .IsGitRepo}}
  {{if .RemoteURL}}
    <div style="margin:8px 0;">Remote: <code>{{.RemoteURL}}</code></div>
    <form method="post" action="/sync" style="margin-top:8px"><button type="submit">Sync</button></form>
  {{else}}
    <div style="margin:8px 0;background:var(--yellow);border:1px solid var(--yellowline);padding:8px;">No Git remote configured. Sync requires a remote repository.</div>
    <form method="post" action="/sync" style="margin-top:8px"><button type="submit">Sync…</button></form>
    <form method="post" action="/sync/set-remote" style="display:inline;margin-left:8px;">
      <input name="url" placeholder="https://... or git@..." style="width:50%" required />
      <button type="submit">Save remote</button>
      <a href="/" style="margin-left:8px;">Cancel</a>
    </form>
  {{end}}
{{else}}
  <div style="margin:8px 0;background:var(--yellow);border:1px solid var(--yellowline);padding:8px;">No Git repository in the .dstask directory. You can clone a remote here.<br/><small>Local directory: <code>{{.RepoDir}}</code></small></div>
  <form method="post" action="/sync/clone-remote">
    <input name="url" placeholder="https://... or git@..." style="width:50%" required />
    <button type="submit">Clone remote</button>
    <a href="/" style="margin-left:8px;">Cancel</a>
  </form>
{{end}}`) // placeholder
		username, _ := auth.UsernameFromRequest(r)
		remoteURL, _ := s.runner.GitRemoteURL(username)
		// Prüfe Git-Repo vorhanden
		isRepo := false
		repoDir := ""
		// Primär aus Konfiguration (repos) ableiten
		if home, ok := config.ResolveHomeForUsername(s.cfg, username); ok && home != "" {
			dir := home
			if !strings.HasSuffix(strings.ToLower(dir), ".dstask") {
				dir = dir + string('/') + ".dstask"
			}
			repoDir = dir
			if fi, err := os.Stat(dir + string('/') + ".git"); err == nil && fi.IsDir() {
				isRepo = true
			}
		} else {
			// Fallback: Prozess-HOME verwenden, um dem Nutzer den erwarteten Pfad anzuzeigen
			if h, err := os.UserHomeDir(); err == nil && h != "" {
				d := h
				if !strings.HasSuffix(strings.ToLower(d), ".dstask") {
					d = d + string('/') + ".dstask"
				}
				repoDir = d
				if fi, err := os.Stat(d + string('/') + ".git"); err == nil && fi.IsDir() {
					isRepo = true
				}
			}
		}
		show, entries, moreURL, canMore, ret := s.footerData(r, username)
		_ = t.Execute(w, map[string]any{
			"User":        username,
			"RemoteURL":   remoteURL,
			"IsGitRepo":   isRepo,
			"RepoDir":     repoDir,
			"Active":      activeFromPath(r.URL.Path),
			"Flash":       s.getFlash(r),
			"ShowCmdLog":  show,
			"CmdEntries":  entries,
			"MoreURL":     moreURL,
			"CanShowMore": canMore,
			"ReturnURL":   ret,
		})
	})

	s.mux.HandleFunc("/next", s.taskListHandler("Next", "List next tasks", "next", ""))
	s.mux.HandleFunc("/open", s.taskListHandler("Open", "List open tasks", "show-open", ""))
	s.mux.HandleFunc("/active", s.taskListHandler("Active", "List active tasks", "show-active", "active"))
	s.mux.HandleFunc("/paused", s.taskListHandler("Paused", "List paused tasks", "show-paused", "paused"))
	s.mux.HandleFunc("/unorganised", s.taskListHandler("Unorganised", "List unorganised tasks", "show-unorganised", ""))
	s.mux.HandleFunc("/resolved", s.taskListHandler("Resolved", "List resolved tasks", "show-resolved", "resolved"))

	s.mux.HandleFunc("/tags", func(w http.ResponseWriter, r *http.Request) {
		username, _ := auth.UsernameFromRequest(r)
		res := s.runner.Run(username, 5_000_000_000, "show-tags")
		s.cmdStore.Append(username, "List tags", []string{"show-tags"})
		if res.Err != nil && !res.TimedOut {
			http.Error(w, res.Stderr, http.StatusBadGateway)
			return
		}
		if r.URL.Query().Get("raw") != "1" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			t := s.page(r)
			_, _ = t.New("content").Parse(`<h2>Tags</h2>
{{range .Tags}}<a class="pill" href="{{listURL (print "+" .)}}" title="Show open tasks with this tag">{{.}}</a>{{else}}<p>No tags yet.</p>{{end}}`)
			uname, _ := auth.UsernameFromRequest(r)
			show, entries, moreURL, canMore, ret := s.footerData(r, uname)
			_ = t.Execute(w, map[string]any{
				"Tags":        strings.Fields(res.Stdout),
				"Active":      activeFromPath(r.URL.Path),
				"Flash":       s.getFlash(r),
				"ShowCmdLog":  show,
				"CmdEntries":  entries,
				"MoreURL":     moreURL,
				"CanShowMore": canMore,
				"ReturnURL":   ret,
			})
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		out := strings.TrimSpace(res.Stdout)
		if out == "" {
			out = "No tags yet"
		}
		_, _ = w.Write([]byte(out))
	})

	s.mux.HandleFunc("/projects", func(w http.ResponseWriter, r *http.Request) {
		username, _ := auth.UsernameFromRequest(r)
		res := s.runner.Run(username, 5_000_000_000, "show-projects")
		s.cmdStore.Append(username, "List projects", []string{"show-projects"})
		if res.Err != nil && !res.TimedOut {
			http.Error(w, res.Stderr, http.StatusBadGateway)
			return
		}
		if r.URL.Query().Get("raw") != "1" {
			// Versuche JSON zu erkennen und als Tabelle zu rendern
			if arr, ok := decodeTasksJSONFlexible(res.Stdout); ok && len(arr) > 0 {
				rows := make([]map[string]string, 0, len(arr))
				for _, m := range arr {
					name := trimQuotes(str(firstOf(m, "name", "project")))
					if name == "" {
						continue
					}
					rows = append(rows, map[string]string{
						"name":          name,
						"taskCount":     str(firstOf(m, "taskCount")),
						"resolvedCount": str(firstOf(m, "resolvedCount")),
						"active":        str(firstOf(m, "active")),
						"priority":      str(firstOf(m, "priority")),
					})
				}
				if len(rows) > 0 {
					w.Header().Set("Content-Type", "text/html; charset=utf-8")
					s.renderProjectsTable(w, r, "Projects", rows)
					return
				}
			}
			// Fallback: HTML mit Pre
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			t := s.page(r)
			_, _ = t.New("content").Parse(`<h2>Projects</h2>
<pre style="white-space:pre-wrap;">{{.Out}}</pre>`)
			uname, _ := auth.UsernameFromRequest(r)
			show, entries, moreURL, canMore, ret := s.footerData(r, uname)
			_ = t.Execute(w, map[string]any{
				"Out":         strings.TrimSpace(res.Stdout),
				"Active":      activeFromPath(r.URL.Path),
				"Flash":       s.getFlash(r),
				"ShowCmdLog":  show,
				"CmdEntries":  entries,
				"MoreURL":     moreURL,
				"CanShowMore": canMore,
				"ReturnURL":   ret,
			})
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		out := strings.TrimSpace(res.Stdout)
		if out == "" {
			out = "No projects yet"
		}
		_, _ = w.Write([]byte(out))
	})

	// Templates anzeigen
	s.mux.HandleFunc("/templates", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			// POST: Template erstellen
			if err := r.ParseForm(); err != nil {
				http.Error(w, "invalid form", http.StatusBadRequest)
				return
			}
			summary := strings.TrimSpace(r.FormValue("summary"))
			username, _ := auth.UsernameFromRequest(r)
			if summary == "" {
				s.formFailed(w, r, username, "/templates/new", "The template could not be created: "+summaryMissing)
				return
			}
			tags := strings.TrimSpace(r.FormValue("tags"))
			project := strings.TrimSpace(r.FormValue("project"))
			// Prefer selected existing project if provided
			if ps := strings.TrimSpace(r.FormValue("projectSelect")); ps != "" {
				project = ps
			}
			// Due: prefer date picker if present
			dueDate := strings.TrimSpace(r.FormValue("dueDate"))
			due := sanitizeDueValue(r.FormValue("due"))
			if dueDate != "" {
				due = sanitizeDueValue(dueDate)
			}

			// Compose args per dstask template Syntax: template <summary tokens...> +tags project: due:
			args := []string{"template"}
			args = append(args, summaryTokens(summary)...)
			// Collect tags from existing checkboxes
			for _, t := range r.Form["tagsExisting"] {
				t = strings.TrimSpace(t)
				if t == "" {
					continue
				}
				t = normalizeTag(t)
				if !strings.HasPrefix(t, "+") {
					args = append(args, "+"+t)
				} else {
					args = append(args, t)
				}
			}
			if tags != "" {
				for _, t := range strings.Split(tags, ",") {
					t = strings.TrimSpace(t)
					if t == "" {
						continue
					}
					t = normalizeTag(t)
					if !strings.HasPrefix(t, "+") {
						args = append(args, "+"+t)
					} else {
						args = append(args, t)
					}
				}
			}
			if project != "" {
				args = append(args, "project:"+project)
			}
			if due != "" {
				args = append(args, "due:"+due)
			}

			res := s.runner.Run(username, 10_000_000_000, args...) // 10s
			s.cmdStore.Append(username, "Create template", args)
			if err := s.explain(username, resultError(res)); err != nil {
				applog.Warnf("template creation failed: code=%d timeout=%v err=%v", res.ExitCode, res.TimedOut, res.Err)
				s.formFailed(w, r, username, "/templates/new", "The template could not be created: "+err.Error())
				return
			}
			applog.Infof("template created successfully")
			s.setFlash(w, "success", withTitle("Template created", summary))
			s.autoSync(username)
			http.Redirect(w, r, "/templates", http.StatusSeeOther)
			return
		}

		// GET: Templates anzeigen
		username, _ := auth.UsernameFromRequest(r)
		res := s.runner.Run(username, 5_000_000_000, "show-templates")
		s.cmdStore.Append(username, "List templates", []string{"show-templates"})
		if res.Err != nil && !res.TimedOut {
			http.Error(w, res.Stderr, http.StatusBadGateway)
			return
		}
		templates := parseTemplatesFromOutput(res.Stdout)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		t := s.page(r)
		_, _ = t.New("content").Parse(`
<h2>Templates <a href="/templates/new" style="font-size:14px;font-weight:normal;margin-left:8px;">(New template)</a></h2>
{{if .Templates}}
<table border="1" cellpadding="4" cellspacing="0">
  <thead><tr>
    <th style="width:64px;" class="wide">ID</th>
    <th>Summary</th>
    <th class="wide">Project</th>
    <th class="wide">Tags</th>
    <th style="width:200px;">Actions</th>
  </tr></thead>
  <tbody>
  {{range .Templates}}
    <tr>
      <td class="wide">{{index . "id"}}</td>
      <td class="text"><pre style="margin:0;white-space:pre-wrap;">{{index . "summary"}}</pre></td>
      <td class="wide">{{index . "project"}}</td>
      <td class="wide">{{index . "tags"}}</td>
      <td>
        <form method="get" action="/tasks/new" style="display:inline">
          <input type="hidden" name="template" value="{{index . "id"}}" />
          <button type="submit">use</button>
        </form>
         · <form method="get" action="/templates/{{index . "id"}}/edit" style="display:inline">
           <button type="submit">edit</button>
         </form>
         · <form method="post" action="/templates/{{index . "id"}}/delete" style="display:inline" onsubmit="return confirm('Delete this template?');">
           <button type="submit">delete</button>
         </form>
      </td>
    </tr>
  {{end}}
  </tbody>
</table>
{{else}}
<p>No templates found.</p>
{{end}}
`)
		uname, _ := auth.UsernameFromRequest(r)
		show, entries, moreURL, canMore, ret := s.footerData(r, uname)
		_ = t.Execute(w, map[string]any{
			"Templates":   templates,
			"Active":      activeFromPath(r.URL.Path),
			"Flash":       s.getFlash(r),
			"ShowCmdLog":  show,
			"CmdEntries":  entries,
			"MoreURL":     moreURL,
			"CanShowMore": canMore,
			"ReturnURL":   ret,
		})
	})

	// Template erstellen (Form)
	s.mux.HandleFunc("/templates/new", func(w http.ResponseWriter, r *http.Request) {
		username, _ := auth.UsernameFromRequest(r)
		// Fetch existing projects and tags
		projRes := s.runner.Run(username, 5_000_000_000, "show-projects")
		tagRes := s.runner.Run(username, 5_000_000_000, "show-tags")
		projects := parseProjectsFromOutput(projRes.Stdout)
		tags := parseTagsFromOutput(tagRes.Stdout)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		t := s.page(r)
		_, _ = t.New("content").Parse(`
<h2>New template</h2>
<form method="post" action="/templates">
  <div><label>Summary: <input name="summary" value="{{.Summary}}" required style="width:60%"></label></div>
  <div>
    <label>Project:</label>
    <select name="projectSelect">
      <option value="">(none)</option>
      {{range .Projects}}<option value="{{.}}" {{if and $.HasProjectInSelect (eq $.Project .)}}selected{{end}}>{{.}}</option>{{end}}
    </select>
    <span style="margin:0 8px;">or</span>
    <input name="project" value="{{if not .HasProjectInSelect}}{{.Project}}{{end}}" placeholder="new project" />
  </div>
  <div>
    <label>Tags:</label>
    <div style="max-height:140px;overflow:auto;border:1px solid var(--border);padding:6px;">
      {{range .Tags}}<label style="display:inline-block;margin-right:8px;">
        <input type="checkbox" name="tagsExisting" value="{{.}}" {{if index $.ExistingTags .}}checked{{end}}/> {{.}}
      </label>{{end}}
    </div>
    <div style="margin-top:6px;">
      <label>Add tags (comma-separated): <input name="tags" value="{{.NewTags}}"></label>
    </div>
  </div>
  <div>
    <label>Due:</label>
    <input type="date" name="dueDate" value="{{.DueDate}}" />
    <span style="margin:0 8px;">or</span>
    <input name="due" value="{{.Due}}" placeholder="e.g. friday / 2025-12-31" />
  </div>
  <div style="margin-top:8px;">
    <button type="submit">Create template</button>
    <form method="get" action="/templates" style="display:inline;margin-left:8px;">
      <button type="submit">cancel</button>
    </form>
  </div>
 </form>
        `)
		uname, _ := auth.UsernameFromRequest(r)
		show, entries, moreURL, canMore, ret := s.footerData(r, uname)
		data := map[string]any{
			"Flash":       s.getFlash(r),
			"Active":      activeFromPath(r.URL.Path),
			"Projects":    projects,
			"Tags":        tags,
			"ShowCmdLog":  show,
			"CmdEntries":  entries,
			"MoreURL":     moreURL,
			"CanShowMore": canMore,
			"ReturnURL":   ret,
		}
		s.fillForm(r, uname, data)
		_ = t.Execute(w, data)
	})

	// Template bearbeiten (Form)
	s.mux.HandleFunc("/templates/", func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		if len(parts) < 3 || parts[0] != "templates" {
			http.NotFound(w, r)
			return
		}
		templateID := parts[1]
		action := parts[2]

		username, _ := auth.UsernameFromRequest(r)

		// GET /templates/{id}/edit - Bearbeitungsformular anzeigen
		if action == "edit" && r.Method == http.MethodGet {
			// Hole aktuelles Template
			res := s.runner.Run(username, 5_000_000_000, "show-templates")
			if res.Err != nil && !res.TimedOut {
				http.Error(w, res.Stderr, http.StatusBadGateway)
				return
			}
			templates := parseTemplatesFromOutput(res.Stdout)
			var currentTemplate map[string]string
			for _, t := range templates {
				if t["id"] == templateID {
					currentTemplate = t
					break
				}
			}
			if currentTemplate == nil {
				s.setFlash(w, "error", "Template not found")
				http.Redirect(w, r, "/templates", http.StatusSeeOther)
				return
			}

			// Fetch existing projects and tags
			projRes := s.runner.Run(username, 5_000_000_000, "show-projects")
			tagRes := s.runner.Run(username, 5_000_000_000, "show-tags")
			projects := parseProjectsFromOutput(projRes.Stdout)
			tags := parseTagsFromOutput(tagRes.Stdout)

			// Parse existing tags from template
			existingTags := make(map[string]bool)
			if tagStr := currentTemplate["tags"]; tagStr != "" {
				for _, tag := range strings.Split(tagStr, ", ") {
					tag = strings.TrimSpace(tag)
					if tag != "" {
						existingTags[tag] = true
					}
				}
			}

			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			t := s.page(r)
			_, _ = t.New("content").Parse(`
<h2>Edit template #{{.TemplateID}}</h2>
<form method="post" action="/templates/{{.TemplateID}}/edit">
  <div><label>Summary: <input name="summary" value="{{.Summary}}" required style="width:60%"></label></div>
  <div>
    <label>Project:</label>
    <select name="projectSelect">
      <option value="">(none)</option>
      {{range .Projects}}
        <option value="{{.}}" {{if eq $.Project .}}selected{{end}}>{{.}}</option>
      {{end}}
    </select>
    <span style="margin:0 8px;">or</span>
    <input name="project" value="{{if not .HasProjectInSelect}}{{.Project}}{{end}}" placeholder="new project" />
  </div>
  <div>
    <label>Tags:</label>
    <div style="max-height:140px;overflow:auto;border:1px solid var(--border);padding:6px;">
      {{range .Tags}}
        <label style="display:inline-block;margin-right:8px;">
          <input type="checkbox" name="tagsExisting" value="{{.}}" {{if index $.ExistingTags .}}checked{{end}}/> {{.}}
        </label>
      {{end}}
    </div>
    <div style="margin-top:6px;">
      <label>Add tags (comma-separated): <input name="tags" value="{{.NewTags}}" placeholder="additional tags"></label>
    </div>
  </div>
  <div>
    <label>Due:</label>
    <input type="date" name="dueDate" value="{{.DueDate}}" />
    <span style="margin:0 8px;">or</span>
    <input name="due" value="{{.Due}}" placeholder="e.g. friday / 2025-12-31" />
  </div>
  <div style="margin-top:8px;">
    <button type="submit">Update template</button>
    <form method="get" action="/templates" style="display:inline;margin-left:8px;">
      <button type="submit">cancel</button>
    </form>
  </div>
</form>
`)
			uname, _ := auth.UsernameFromRequest(r)
			show, entries, moreURL, canMore, ret := s.footerData(r, uname)

			// Parse due date to YYYY-MM-DD format if it's a date
			dueDateValue := ""
			dueValue := sanitizeDueValue(currentTemplate["due"])
			if dueValue != "" {
				if t := parseTimeOrZero(dueValue); !t.IsZero() {
					dueDateValue = t.Format("2006-01-02")
					dueValue = "" // Clear due field if we can parse it as date
				}
			}

			hasProjectInSelect := false
			for _, p := range projects {
				if p == currentTemplate["project"] {
					hasProjectInSelect = true
					break
				}
			}

			data := map[string]any{
				"Flash":              s.getFlash(r),
				"TemplateID":         templateID,
				"Summary":            currentTemplate["summary"],
				"Project":            currentTemplate["project"],
				"HasProjectInSelect": hasProjectInSelect,
				"DueDate":            dueDateValue,
				"Due":                dueValue,
				"Projects":           projects,
				"Tags":               tags,
				"ExistingTags":       existingTags,
				"Active":             activeFromPath(r.URL.Path),
				"ShowCmdLog":         show,
				"CmdEntries":         entries,
				"MoreURL":            moreURL,
				"CanShowMore":        canMore,
				"ReturnURL":          ret,
			}
			s.fillForm(r, uname, data)
			_ = t.Execute(w, data)
			return
		}

		// POST /templates/{id}/edit - Template aktualisieren
		if action == "edit" && r.Method == http.MethodPost {
			if err := r.ParseForm(); err != nil {
				http.Error(w, "invalid form", http.StatusBadRequest)
				return
			}
			summary := strings.TrimSpace(r.FormValue("summary"))
			task := s.findTask(username, templateID, "show-templates")
			if task == nil {
				s.setFlash(w, "error", "Template not found")
				http.Redirect(w, r, "/templates", http.StatusSeeOther)
				return
			}
			if summary == "" {
				s.formFailed(w, r, username, "/templates/"+templateID+"/edit", "The template could not be changed: "+summaryMissing)
				return
			}
			if err := s.applyEdit(username, templateID, "Update template", r.Form, task); err != nil {
				applog.Warnf("template update failed: %v", err)
				s.formFailed(w, r, username, "/templates/"+templateID+"/edit", "The template could not be changed: "+err.Error())
				return
			}
			s.setFlash(w, "success", withTitle("Template updated", summary))
			s.autoSync(username)
			http.Redirect(w, r, "/templates", http.StatusSeeOther)
			return
		}

		// POST /templates/{id}/delete - Template löschen
		if action == "delete" && r.Method == http.MethodPost {
			title := str(firstOf(s.findTask(username, templateID, "show-templates"), "summary", "Summary"))
			res := s.runner.Run(username, 5_000_000_000, "remove", templateID)
			s.cmdStore.Append(username, "Delete template", []string{"remove", templateID})
			if err := s.explain(username, resultError(res)); err != nil {
				applog.Warnf("template deletion failed: code=%d timeout=%v err=%v", res.ExitCode, res.TimedOut, res.Err)
				s.setFlash(w, "error", "The template could not be deleted: "+err.Error())
			} else {
				s.setFlash(w, "success", withTitle("Template deleted", title))
				s.autoSync(username)
			}
			http.Redirect(w, r, "/templates", http.StatusSeeOther)
			return
		}

		http.NotFound(w, r)
	})

	// Context anzeigen/setzen
	s.mux.HandleFunc("/context", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			username, _ := auth.UsernameFromRequest(r)
			res := s.runner.Run(username, 5_000_000_000, "context")
			s.cmdStore.Append(username, "Show context", []string{"context"})
			if res.Err != nil && !res.TimedOut {
				http.Error(w, res.Stderr, http.StatusBadGateway)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			t := s.page(r)
			_, _ = t.New("content").Parse(`<h2>Context</h2>
<pre>{{.Out}}</pre>
<form method="post" action="/context">
  <div><label>New context (e.g. +work project:dstask): <input name="value"></label></div>
  <div>
    <button type="submit">Apply</button>
    <button type="submit" name="clear" value="1">Clear</button>
  </div>
</form>`)
			uname, _ := auth.UsernameFromRequest(r)
			show, entries, moreURL, canMore, ret := s.footerData(r, uname)
			_ = t.Execute(w, map[string]any{
				"Out":         strings.TrimSpace(res.Stdout),
				"Active":      activeFromPath(r.URL.Path),
				"Flash":       s.getFlash(r),
				"ShowCmdLog":  show,
				"CmdEntries":  entries,
				"MoreURL":     moreURL,
				"CanShowMore": canMore,
				"ReturnURL":   ret,
			})
		case http.MethodPost:
			if err := r.ParseForm(); err != nil {
				http.Error(w, "invalid form", http.StatusBadRequest)
				return
			}
			username, _ := auth.UsernameFromRequest(r)
			if r.FormValue("clear") == "1" {
				res := s.runner.Run(username, 5_000_000_000, "context", "none")
				s.cmdStore.Append(username, "Clear context", []string{"context", "none"})
				if err := resultError(res); err != nil {
					s.setFlash(w, "error", "The context could not be cleared: "+err.Error())
					http.Redirect(w, r, "/context", http.StatusSeeOther)
					return
				}
				s.setFlash(w, "success", "Context cleared")
				http.Redirect(w, r, "/context", http.StatusSeeOther)
				return
			}
			val := strings.TrimSpace(r.FormValue("value"))
			if val == "" {
				http.Error(w, "value required", http.StatusBadRequest)
				return
			}
			// Each operator must be its own argument; there is no shell to split them
			args := append([]string{"context"}, strings.Fields(val)...)
			res := s.runner.Run(username, 5_000_000_000, args...)
			s.cmdStore.Append(username, "Set context", args)
			if err := resultError(res); err != nil {
				s.setFlash(w, "error", "The context could not be set: "+err.Error())
				http.Redirect(w, r, "/context", http.StatusSeeOther)
				return
			}
			s.setFlash(w, "success", withTitle("Context set", val))
			http.Redirect(w, r, "/context", http.StatusSeeOther)
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})

	// Task erstellen (Form)
	s.mux.HandleFunc("/tasks/new", func(w http.ResponseWriter, r *http.Request) {
		username, _ := auth.UsernameFromRequest(r)
		// Fetch existing projects and tags
		projRes := s.runner.Run(username, 5_000_000_000, "show-projects")
		tagRes := s.runner.Run(username, 5_000_000_000, "show-tags")
		tmplRes := s.runner.Run(username, 5_000_000_000, "show-templates")
		projects := parseProjectsFromOutput(projRes.Stdout)
		tags := parseTagsFromOutput(tagRes.Stdout)
		templates := parseTemplatesFromOutput(tmplRes.Stdout)
		selectedTemplate := r.URL.Query().Get("template")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		t := s.page(r)
		_, _ = t.New("content").Parse(`
<h2>New task</h2>
<form method="post" action="/tasks">
  <div><label>Summary: <input name="summary" value="{{.Summary}}" required style="width:60%"></label></div>
  <div>
    <label>Project:</label>
    <select name="projectSelect">
      <option value="">(none)</option>
      {{range .Projects}}<option value="{{.}}" {{if and $.HasProjectInSelect (eq $.Project .)}}selected{{end}}>{{.}}</option>{{end}}
    </select>
    <span style="margin:0 8px;">or</span>
    <input name="project" value="{{if not .HasProjectInSelect}}{{.Project}}{{end}}" placeholder="new project" />
  </div>
  <div>
    <label>Tags:</label>
    <div style="max-height:140px;overflow:auto;border:1px solid var(--border);padding:6px;">
      {{range .Tags}}<label style="display:inline-block;margin-right:8px;">
        <input type="checkbox" name="tagsExisting" value="{{.}}" {{if index $.ExistingTags .}}checked{{end}}/> {{.}}
      </label>{{end}}
    </div>
    <div style="margin-top:6px;">
      <label>Add tags (comma-separated): <input name="tags" value="{{.NewTags}}"></label>
    </div>
  </div>
  <div>
    <label>Due:</label>
    <input type="date" name="dueDate" value="{{.DueDate}}" />
    <span style="margin:0 8px;">or</span>
    <input name="due" value="{{.Due}}" placeholder="e.g. friday / 2025-12-31" />
  </div>
  <div>
    <label>Priority:</label>
    <select name="priority">
      <option value="">(default)</option>
      <option value="P0" {{if eq .Priority "P0"}}selected{{end}}>P0 (Critical)</option>
      <option value="P1" {{if eq .Priority "P1"}}selected{{end}}>P1 (High)</option>
      <option value="P2" {{if eq .Priority "P2"}}selected{{end}}>P2 (Normal)</option>
      <option value="P3" {{if eq .Priority "P3"}}selected{{end}}>P3 (Low)</option>
    </select>
  </div>
  <div>
    <label>Notes (markdown supported):
      <textarea name="notes" rows="5" style="width:100%;box-sizing:border-box;font-family:monospace;">{{.Notes}}</textarea>
    </label>
  </div>
  <div>
    <label>Template:</label>
    <select name="template">
      <option value="">(none)</option>
      {{range .Templates}}<option value="{{index . "id"}}" {{if eq $.SelectedTemplate (index . "id")}}selected{{end}}>#{{index . "id"}}: {{index . "summary"}}</option>{{end}}
    </select>
  </div>
  {{template "musicFields" .}}
  <div style="margin-top:8px;"><button type="submit">Create</button>
    <button type="submit" name="start" value="1" title="Create the task and mark it as active">Create and start</button></div>
 </form>
        `)
		uname, _ := auth.UsernameFromRequest(r)
		show, entries, moreURL, canMore, ret := s.footerData(r, uname)
		data := map[string]any{
			"Flash":  s.getFlash(r),
			"Active": activeFromPath(r.URL.Path), "Projects": projects, "Tags": tags, "Templates": templates, "SelectedTemplate": selectedTemplate,
			"Stations": s.knownStations(uname),
			"ShowCmdLog": show, "CmdEntries": entries, "MoreURL": moreURL, "CanShowMore": canMore, "ReturnURL": ret,
		}
		s.fillForm(r, uname, data)
		_ = t.Execute(w, data)
	})

	// Task erstellen (POST)
	s.mux.HandleFunc("/tasks", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if err := r.ParseForm(); err != nil {
			http.Error(w, "invalid form", http.StatusBadRequest)
			return
		}
		username, _ := auth.UsernameFromRequest(r)
		summary := strings.TrimSpace(r.FormValue("summary"))
		if summary == "" {
			s.formFailed(w, r, username, "/tasks/new", "The task could not be created: "+summaryMissing)
			return
		}
		tags := strings.TrimSpace(r.FormValue("tags"))
		project := strings.TrimSpace(r.FormValue("project"))
		// Prefer selected existing project if provided
		if ps := strings.TrimSpace(r.FormValue("projectSelect")); ps != "" {
			project = ps
		}
		// Due: prefer date picker if present
		dueDate := strings.TrimSpace(r.FormValue("dueDate"))
		due := sanitizeDueValue(r.FormValue("due"))
		if dueDate != "" {
			due = sanitizeDueValue(dueDate)
		}

		// Compose args per dstask add Syntax: add <summary tokens...> +tags project: due:
		args := []string{"add"}
		args = append(args, summaryTokens(summary)...)
		// Collect tags from existing checkboxes
		for _, t := range r.Form["tagsExisting"] {
			t = strings.TrimSpace(t)
			if t == "" {
				continue
			}
			t = normalizeTag(t)
			if !strings.HasPrefix(t, "+") {
				args = append(args, "+"+t)
			} else {
				args = append(args, t)
			}
		}
		if tags != "" {
			for _, t := range strings.Split(tags, ",") {
				t = strings.TrimSpace(t)
				if t == "" {
					continue
				}
				t = normalizeTag(t)
				if strings.HasPrefix(t, "+") { // allow user to prefix (rare)
					args = append(args, t)
				} else {
					args = append(args, "+"+t)
				}
			}
		}
		if project != "" {
			args = append(args, "project:"+project)
		}
		if due != "" {
			args = append(args, "due:"+due)
		}
		// Template support
		if templateID := strings.TrimSpace(r.FormValue("template")); templateID != "" {
			args = append(args, "template:"+templateID)
		}
		switch p := r.FormValue("priority"); p {
		case "P0", "P1", "P2", "P3":
			args = append(args, p)
		}
		// dstask reads everything after "/" as note. As in taskActionArgs, the
		// leading space keeps notes such as "2" or "+tag" from being interpreted.
		if notes := strings.TrimSpace(strings.ReplaceAll(r.FormValue("notes"), "\r\n", "\n")); notes != "" {
			args = append(args, "/", " "+notes)
		}
		res := s.runner.Run(username, 10_000_000_000, args...) // 10s
		s.cmdStore.Append(username, "New task", append([]string{"add"}, args[1:]...))
		err := s.explain(username, resultError(res))
		id := addedTaskID(res.Stdout)
		if err != nil {
			applog.Warnf("creating a task failed: %v", err)
			if id == "" {
				s.formFailed(w, r, username, "/tasks/new", "The task could not be created: "+err.Error())
				return
			}
		}
		s.taskCreated(w, r, username, id, summary, err)
		s.autoSync(username)
		http.Redirect(w, r, "/open?html=1", http.StatusSeeOther)
	})

	// Task Aktionen: /tasks/{id}/start|stop|done|remove|log|note
	// Open URLs: /tasks/{id}/open
	s.mux.HandleFunc("/tasks/", func(w http.ResponseWriter, r *http.Request) {
		applog.Infof("/tasks: %s %s", r.Method, r.URL.Path)
		// Parse path parts
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		// Handle task actions first (start|stop|done|remove|log)
		if len(parts) == 3 && parts[0] == "tasks" {
			act := strings.TrimSpace(parts[2])
			if act == "start" || act == "stop" || act == "done" || act == "remove" || act == "log" || act == "note" {
				// POST only: GET would bypass the cross-origin check (e.g. via <img src>)
				if r.Method != http.MethodPost {
					w.Header().Set("Allow", http.MethodPost)
					http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
					return
				}
				id := strings.TrimSpace(parts[1])
				if id == "" {
					http.NotFound(w, r)
					return
				}
				username, _ := auth.UsernameFromRequest(r)
				tasks, title := s.musicTasks(username, act), s.taskTitle(username, id)
				if err := s.runTaskAction(username, act, id, r.FormValue("note")); err != nil {
					applog.Warnf("/tasks action failed: %s %s: %v", act, id, err)
					s.setFlash(w, "error", actionError(act, err))
				} else {
					applog.Infof("/tasks action ok: %s %s", act, id)
					s.setFlash(w, "success", withMusicToken(s.musicToken(username, act, tasks[id]), actionMessage(act, title)))
					s.autoSync(username)
				}
				http.Redirect(w, r, "/open?html=1", http.StatusSeeOther)
				return
			}
		}
		// Prüfe auf GET /tasks/{id}/open für URL-Anzeige

		if len(parts) == 3 && parts[0] == "tasks" && parts[2] == "open" && r.Method == http.MethodGet {
			id := parts[1]
			if id == "" {
				http.NotFound(w, r)
				return
			}
			username, _ := auth.UsernameFromRequest(r)
			task := s.findTask(username, id, id)
			if task == nil {
				s.taskGone(w, r)
				return
			}

			// Extract URLs from summary and notes
			summary := str(firstOf(task, "summary", "description"))
			notes := str(firstOf(task, "notes", "annotations"))

			allText := summary + " " + notes
			urls := extractURLs(allText)

			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			tpl := s.page(r)
			_, _ = tpl.New("content").Parse(`
<h2>URLs in Task #{{.ID}}</h2>
<p><strong>Summary:</strong> {{.Summary}}</p>
{{if .URLs}}
<ul>
{{range .URLs}}
  <li><a href="{{.}}" target="_blank" rel="noopener">{{.}}</a></li>
{{end}}
</ul>
{{else}}
<p>No URLs found in this task.</p>
{{end}}
<p><a href="/open?html=1">Back to tasks</a></p>
`)

			uname, _ := auth.UsernameFromRequest(r)
			show, entries, moreURL, canMore, ret := s.footerData(r, uname)
			_ = tpl.Execute(w, map[string]any{
				"Flash":       s.getFlash(r),
				"ID":          id,
				"Summary":     summary,
				"URLs":        urls,
				"Active":      activeFromPath(r.URL.Path),
				"ShowCmdLog":  show,
				"CmdEntries":  entries,
				"MoreURL":     moreURL,
				"CanShowMore": canMore,
				"ReturnURL":   ret,
			})
			return
		}

		// GET /tasks/{id}/edit - Bearbeitungsformular anzeigen
		if len(parts) == 3 && parts[0] == "tasks" && parts[2] == "edit" && r.Method == http.MethodGet {
			id := parts[1]
			if id == "" {
				http.NotFound(w, r)
				return
			}
			username, _ := auth.UsernameFromRequest(r)

			task := s.findTask(username, id, id)
			if task == nil {
				applog.Warnf("task %s: not found", id)
				s.taskGone(w, r)
				return
			}

			// Fetch existing projects and tags
			projRes := s.runner.Run(username, 5_000_000_000, "show-projects")
			tagRes := s.runner.Run(username, 5_000_000_000, "show-tags")
			projects := parseProjectsFromOutput(projRes.Stdout)
			tags := parseTagsFromOutput(tagRes.Stdout)

			// Parse task data
			summary := trimQuotes(str(firstOf(task, "summary", "Summary", "description", "Description")))
			project := trimQuotes(str(firstOf(task, "project", "Project")))
			priority := str(firstOf(task, "priority", "Priority"))
			notes := trimQuotes(str(firstOf(task, "notes", "annotations", "note")))

			// Parse existing tags from task
			existingTags := make(map[string]bool)
			for _, tag := range taskTags(task) {
				existingTags[tag] = true
			}

			dueDateValue, dueValue := taskDue(task)
			sourceName, sourceURL := s.sourceLink(username, str(firstOf(task, "uuid", "UUID")))

			hasProjectInSelect := false
			for _, p := range projects {
				if p == project {
					hasProjectInSelect = true
					break
				}
			}

			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			t := s.page(r)
			// Load existing music mapping for this task
			mm, _ := s.loadMusic(username)
			var mname, murl string
			if mm != nil {
				if tm, ok := mm.Tasks[str(firstOf(task, "uuid", "UUID"))]; ok {
					mname, murl = tm.Name, tm.URL
				}
			}
			_, _ = t.New("content").Parse(`
<h2>Edit task #{{.TaskID}}</h2>
{{if .SourceURL}}<p><a href="{{.SourceURL}}" target="_blank" rel="noopener noreferrer">Open in {{.SourceName}}</a></p>{{end}}
{{template "taskTime" .}}
<form method="post" action="/tasks/{{.TaskID}}/edit">
  <input type="hidden" name="return_to" value="{{.Referer}}"/>
  <div><label>Summary: <input name="summary" value="{{.Summary}}" required style="width:60%"></label></div>
  <div>
    <label>Project:</label>
    <select name="projectSelect">
      <option value="">(none)</option>
      {{range .Projects}}
        <option value="{{.}}" {{if eq $.Project .}}selected{{end}}>{{.}}</option>
      {{end}}
    </select>
    <span style="margin:0 8px;">or</span>
    <input name="project" value="{{if not .HasProjectInSelect}}{{.Project}}{{end}}" placeholder="new project" />
  </div>
  <div>
    <label>Priority:</label>
    <select name="priority">
      <option value="">(none)</option>
      <option value="P0" {{if eq .Priority "P0"}}selected{{end}}>P0 (Critical)</option>
      <option value="P1" {{if eq .Priority "P1"}}selected{{end}}>P1 (High)</option>
      <option value="P2" {{if eq .Priority "P2"}}selected{{end}}>P2 (Normal)</option>
      <option value="P3" {{if eq .Priority "P3"}}selected{{end}}>P3 (Low)</option>
    </select>
  </div>
  <div>
    <label>Tags:</label>
    <div style="max-height:140px;overflow:auto;border:1px solid var(--border);padding:6px;">
      {{range .Tags}}
        <label style="display:inline-block;margin-right:8px;">
          <input type="checkbox" name="tagsExisting" value="{{.}}" {{if index $.ExistingTags .}}checked{{end}}/> {{.}}
        </label>
      {{end}}
    </div>
    <div style="margin-top:6px;">
      <label>Add tags (comma-separated): <input name="tags" value="{{.NewTags}}" placeholder="additional tags"></label>
    </div>
  </div>
  <div>
    <label>Due:</label>
    <input type="date" name="dueDate" value="{{.DueDate}}" />
    <span style="margin:0 8px;">or</span>
    <input name="due" value="{{.Due}}" placeholder="e.g. friday / 2025-12-31" />
  </div>
  <div>
    <label>Notes (markdown supported):
      <textarea name="notes" rows="10" style="width:100%;box-sizing:border-box;font-family:monospace;">{{.Notes}}</textarea>
    </label>
    {{if .Notes}}
    <div style="margin-top:8px;">
      <strong>Preview:</strong>
      <div class="notes-content">{{renderMarkdown .Notes}}</div>
    </div>
    {{end}}
  </div>
  {{template "musicFields" .}}
  <div style="margin-top:8px;">
    <button type="submit" title="Save changes to task">Update task</button>
    <a href="{{.Referer}}" style="margin-left:8px;" title="Cancel editing and return to previous page">Cancel</a>
  </div>
</form>
`)

			// Get referer for cancel button
			referer := r.Header.Get("Referer")
			if referer == "" {
				referer = "/open?html=1"
			}

			uname, _ := auth.UsernameFromRequest(r)
			show, entries, moreURL, canMore, ret := s.footerData(r, uname)
			data := map[string]any{
				"Flash":              s.getFlash(r),
				"SourceName":         sourceName,
				"SourceURL":          sourceURL,
				"Time":               s.taskTimes(username)[str(firstOf(task, "uuid", "UUID"))],
				"TaskID":             id,
				"Summary":            summary,
				"Project":            project,
				"Priority":           priority,
				"HasProjectInSelect": hasProjectInSelect,
				"DueDate":            dueDateValue,
				"Due":                dueValue,
				"Notes":              notes,
				"Projects":           projects,
				"Tags":               tags,
				"ExistingTags":       existingTags,
				"Referer":            referer,
				"MusicName":          mname,
				"MusicURL":           murl,
				"Stations":           s.knownStations(uname),
				"Active":             activeFromPath(r.URL.Path),
				"ShowCmdLog":         show,
				"CmdEntries":         entries,
				"MoreURL":            moreURL,
				"CanShowMore":        canMore,
				"ReturnURL":          ret,
			}
			s.fillForm(r, uname, data)
			_ = t.Execute(w, data)
			return
		}

		// POST /tasks/{id}/edit - Task aktualisieren
		if len(parts) == 3 && parts[0] == "tasks" && parts[2] == "edit" && r.Method == http.MethodPost {
			id := parts[1]
			if id == "" {
				http.NotFound(w, r)
				return
			}
			if err := r.ParseForm(); err != nil {
				http.Error(w, "invalid form", http.StatusBadRequest)
				return
			}
			username, _ := auth.UsernameFromRequest(r)

			summary := strings.TrimSpace(r.FormValue("summary"))
			task := s.findTask(username, id, id)
			if task == nil {
				s.taskGone(w, r)
				return
			}
			if summary == "" {
				s.formFailed(w, r, username, "/tasks/"+id+"/edit", "The task could not be changed: "+summaryMissing)
				return
			}
			if err := s.explain(username, s.applyEdit(username, id, "Edit task", r.Form, task)); err != nil {
				applog.Warnf("task edit failed: %v", err)
				s.formFailed(w, r, username, "/tasks/"+id+"/edit", "The task could not be changed: "+err.Error())
				return
			}
			uuid := str(firstOf(task, "uuid", "UUID"))
			before := s.musicToken(username, "start", uuid)
			if err := s.saveTaskMusic(username, uuid, r.Form); err != nil {
				applog.Warnf("failed to save music for task %s: %v", id, err)
			}
			s.autoSync(username)
			// If the task is already running, the player follows a changed station
			token := s.musicToken(username, "start", uuid)
			if str(firstOf(task, "status")) != "active" || token == before {
				token = ""
			} else if token == "" {
				token = musicStopToken(uuid)
			}
			s.setFlash(w, "success", withMusicToken(token, withTitle("Task updated", summary)))
			// Redirect to return_to from form if available, otherwise try referer, otherwise /open
			returnTo := strings.TrimSpace(r.FormValue("return_to"))
			if returnTo == "" {
				returnTo = r.Header.Get("Referer")
			}
			// If return_to points to the edit page itself, redirect to /open instead
			if returnTo == "" || strings.Contains(returnTo, "/tasks/"+id+"/edit") {
				returnTo = "/open?html=1"
			}
			http.Redirect(w, r, localURL(r, returnTo, "/open?html=1"), http.StatusSeeOther)
			return
		}

		http.NotFound(w, r)
	})

	// Einfache Aktionsseite (UI-Politur): ID + Aktion auswählen
	// The former page with a form for actions by task ID; the task lists offer them now
	s.mux.Handle("/tasks/action", http.RedirectHandler("/open?html=1", http.StatusSeeOther))

	// Task action by ID
	s.mux.HandleFunc("/tasks/submit", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if err := r.ParseForm(); err != nil {
			http.Error(w, "invalid form", http.StatusBadRequest)
			return
		}
		id := strings.TrimSpace(r.FormValue("id"))
		action := strings.TrimSpace(r.FormValue("action"))
		note := strings.TrimSpace(r.FormValue("note"))
		if id == "" || action == "" {
			http.Error(w, "id/action required", http.StatusBadRequest)
			return
		}
		username, _ := auth.UsernameFromRequest(r)
		tasks, title := s.musicTasks(username, action), s.taskTitle(username, id)
		if err := s.runTaskAction(username, action, id, note); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		s.setFlash(w, "success", withMusicToken(s.musicToken(username, action, tasks[id]), actionMessage(action, title)))
		s.autoSync(username)
		http.Redirect(w, r, "/open?html=1", http.StatusSeeOther)
	})

	// Task ändern (Project/Priority/Due/Tags)
	s.mux.HandleFunc("/tasks/modify", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if err := r.ParseForm(); err != nil {
			http.Error(w, "invalid form", http.StatusBadRequest)
			return
		}
		id := strings.TrimSpace(r.FormValue("id"))
		if id == "" {
			http.Error(w, "id required", http.StatusBadRequest)
			return
		}
		project := strings.TrimSpace(r.FormValue("project"))
		priority := strings.TrimSpace(r.FormValue("priority"))
		due := sanitizeDueValue(r.FormValue("due"))
		addTags := strings.TrimSpace(r.FormValue("addTags"))
		removeTags := strings.TrimSpace(r.FormValue("removeTags"))

		args := []string{"modify"}
		if project != "" {
			args = append(args, "project:"+project)
		}
		if priority != "" {
			args = append(args, priority)
		}
		if due != "" {
			args = append(args, "due:"+due)
		}
		if addTags != "" {
			for _, t := range strings.Split(addTags, ",") {
				t = strings.TrimSpace(t)
				if t == "" {
					continue
				}
				t = normalizeTag(t)
				if !strings.HasPrefix(t, "+") {
					t = "+" + t
				}
				args = append(args, t)
			}
		}
		if removeTags != "" {
			for _, t := range strings.Split(removeTags, ",") {
				t = strings.TrimSpace(t)
				if t == "" {
					continue
				}
				t = normalizeTag(t)
				if !strings.HasPrefix(t, "-") {
					t = "-" + t
				}
				args = append(args, t)
			}
		}
		username, _ := auth.UsernameFromRequest(r)
		// dstask modify erwartet Syntax: dstask <id> modify ... (laut usage)
		full := append([]string{id}, args...)
		res := s.runner.Run(username, 10*time.Second, full...)
		if res.Err != nil || res.ExitCode != 0 || res.TimedOut {
			http.Error(w, res.Stderr, http.StatusBadRequest)
			return
		}
		s.setFlash(w, "success", withTitle("Task updated", s.taskTitle(username, id)))
		s.autoSync(username)
		http.Redirect(w, r, "/open?html=1", http.StatusSeeOther)
	})

	// Version anzeigen
	s.mux.HandleFunc("/version", func(w http.ResponseWriter, r *http.Request) {
		username, _ := auth.UsernameFromRequest(r)
		res := s.runner.Run(username, 5_000_000_000, "version")
		s.cmdStore.Append(username, "Show version", []string{"version"})
		if res.Err != nil && !res.TimedOut {
			http.Error(w, res.Stderr, http.StatusBadGateway)
			return
		}
		out := strings.TrimSpace(res.Stdout)
		if out == "" {
			out = "Unknown"
		}
		if r.URL.Query().Get("raw") == "1" {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = w.Write([]byte(out))
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		t := s.page(r)
		_, _ = t.New("content").Parse(versionPage)
		uname, _ := auth.UsernameFromRequest(r)
		show, entries, moreURL, canMore, ret := s.footerData(r, uname)
		_ = t.Execute(w, map[string]any{
			"Out":         out,
			"Active":      activeFromPath(r.URL.Path),
			"Flash":       s.getFlash(r),
			"ShowCmdLog":  show,
			"CmdEntries":  entries,
			"MoreURL":     moreURL,
			"CanShowMore": canMore,
			"ReturnURL":   ret,
		})
	})

	// Sync anzeigen/ausführen
	s.mux.HandleFunc("/sync", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			t := s.page(r)
			_, _ = t.New("content").Parse(`<h2>Sync</h2>
<p>Runs <code>dstask sync</code> (pull, merge, push). The underlying repo must have a remote with an upstream branch.</p>
<form method="post" action="/sync"><button type="submit">Sync now</button></form>`)
			_ = t.Execute(w, nil)
		case http.MethodPost:
			username, _ := auth.UsernameFromRequest(r)
			applog.Infof("/sync POST from %s", username)
			// Falls kein Git-Repo vorhanden ist, biete Clone-Form an
			if uhome, ok := config.ResolveHomeForUsername(s.cfg, username); ok && uhome != "" {
				dir := uhome
				if !strings.HasSuffix(strings.ToLower(dir), ".dstask") {
					dir = dir + string('/') + ".dstask"
				}
				if _, err := os.Stat(dir + string('/') + ".git"); err != nil {
					w.Header().Set("Content-Type", "text/html; charset=utf-8")
					t := s.page(r)
					_, _ = t.New("content").Parse(`<h2>Clone remote</h2>
<p>No Git repository found. Enter a remote URL to clone it to <code>~/.dstask</code>.</p>
<form method="post" action="/sync/clone-remote">
  <div><label>Remote URL: <input name="url" required style="width:60%" placeholder="https://... or git@..." /></label></div>
  <div style="margin-top:8px;">
    <button type="submit">Clone</button>
    <a href="/" style="margin-left:8px;">Cancel</a>
  </div>
</form>`)
					_ = t.Execute(w, nil)
					return
				}
			}
			// Falls kein Remote gesetzt ist, biete Remote-Form an
			if u, _ := s.runner.GitRemoteURL(username); strings.TrimSpace(u) == "" {
				applog.Warnf("/sync: no remote configured for %s", username)
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				t := s.page(r)
				_, _ = t.New("content").Parse(`<h2>Configure remote</h2>
<p>Sync requires a remote repository. Enter a Git remote URL (e.g. <code>git@github.com:user/repo.git</code> or <code>https://github.com/user/repo.git</code>).</p>
<form method="post" action="/sync/set-remote">
  <div><label>Remote URL: <input name="url" required style="width:60%" placeholder="https://... or git@..." /></label></div>
  <div style="margin-top:8px;">
    <button type="submit">Save remote</button>
    <a href="/" style="margin-left:8px;">Cancel</a>
  </div>
</form>`)
				_ = t.Execute(w, nil)
				return
			}
			// The first sync needs a commit and an upstream branch
			var res dstask.Result
			prepErr := s.runner.PrepareSync(username)
			if dirty, err := dstask.IsRepoDirty(s.cfg, username); err == nil && dirty {
				s.setFlash(w, "warning", "Local .dstask repository has uncommitted changes. Please commit or pull before syncing again.")
			}
			if prepErr != nil {
				applog.Warnf("/sync: preparing the first sync failed for %s: %v", username, prepErr)
				res = dstask.Result{Err: prepErr, ExitCode: -1, Stderr: prepErr.Error()}
			} else {
				res = s.runner.Sync(username, 30*time.Second)
				s.cmdStore.Append(username, "Sync", []string{"sync"})
			}
			if resultError(res) == nil {
				s.setSyncResult(username, nil)
			}
			applog.Infof("/sync: finished for %s: code=%d timeout=%v err=%v", username, res.ExitCode, res.TimedOut, res.Err)
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			t := s.page(r)
			// Erkennung gängiger Git-Fehler für hilfreiche Hinweise
			hint := ""
			out := strings.TrimSpace(res.Stdout + "\n" + res.Stderr)
			if strings.Contains(out, "There is no tracking information for the current branch") {
				hint = `No upstream is set. Set it in the .dstask repository, e.g.:<br>
<pre>git remote add origin &lt;REMOTE_URL&gt;
git push -u origin master</pre>`
			} else if strings.Contains(out, "refusing to merge unrelated histories") {
				hint = `The remote repository was not created from the tasks on this computer. If it is a new one, for example with a README, use an empty repository instead. To use its tasks here, rename the local <code>.dstask</code> directory and clone the remote on the home page.`
			}
			status := "successful"
			if res.Err != nil || res.ExitCode != 0 {
				status = "failed"
			}
			_, _ = t.New("content").Parse(`<h2>Sync: {{.Status}}</h2>
{{if .Hint}}<div style="background:var(--yellow);padding:8px;border:1px solid var(--yellowline);margin-bottom:8px;">{{.Hint}}</div>{{end}}
<pre style="white-space: pre-wrap;">{{.Out}}</pre>
<p><a href="/open?html=1">Back to list</a></p>`)
			_ = t.Execute(w, map[string]any{
				"Status": status,
				"Out":    out,
				"Hint":   template.HTML(hint),
				"Active": activeFromPath(r.URL.Path),
				"Flash":  s.getFlash(r),
			})
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})

	// Remote setzen
	s.mux.HandleFunc("/sync/set-remote", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		// (removed stray /tasks/{id}/{action} handler here; real handler is in /tasks/ route)

		if err := r.ParseForm(); err != nil {
			http.Error(w, "invalid form", http.StatusBadRequest)
			return
		}
		url := strings.TrimSpace(r.FormValue("url"))
		if url == "" {
			http.Error(w, "url required", http.StatusBadRequest)
			return
		}
		username, _ := auth.UsernameFromRequest(r)
		applog.Infof("/sync/set-remote from %s: url=%s", username, dstask.RedactURL(url))
		if err := s.runner.GitSetRemoteOrigin(username, url); err != nil {
			s.setFlash(w, "error", "The remote could not be saved: "+stripANSI(err.Error()))
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		s.setFlash(w, "success", "Remote saved. Run Sync now to transfer your tasks.")
		http.Redirect(w, r, "/", http.StatusSeeOther)
	})

	// Remote klonen
	s.mux.HandleFunc("/sync/clone-remote", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if err := r.ParseForm(); err != nil {
			http.Error(w, "invalid form", http.StatusBadRequest)
			return
		}
		url := strings.TrimSpace(r.FormValue("url"))
		if url == "" {
			http.Error(w, "url required", http.StatusBadRequest)
			return
		}
		username, _ := auth.UsernameFromRequest(r)
		applog.Infof("/sync/clone-remote from %s: url=%s", username, dstask.RedactURL(url))
		if err := s.runner.GitCloneRemote(username, url); err != nil {
			s.setFlash(w, "error", "The repository could not be cloned: "+stripANSI(err.Error()))
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		if _, err := s.runner.GitSetUpstreamIfMissing(username); err != nil {
			applog.Warnf("/sync/clone-remote: failed to set upstream: %v", err)
			s.setFlash(w, "warning", "Repository cloned, but the upstream could not be set.")
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		s.setFlash(w, "success", "Repository cloned. You can run Sync now.")
		http.Redirect(w, r, "/", http.StatusSeeOther)
	})

	s.mux.HandleFunc("/undo", s.undoHandler)
	s.mux.HandleFunc("/now", s.handleNow)
	s.mux.HandleFunc("/connect", s.handleConnect)
	s.mux.HandleFunc("/sources", s.handleSources)
	s.mux.HandleFunc("/sources/", s.handleSources)
	s.mux.HandleFunc("/logout", s.handleLogout)
	s.mux.HandleFunc("/history", s.historyHandler)
	s.mux.HandleFunc("/time", s.handleTime)
	s.mux.HandleFunc("/time/", s.handleCorrectTime)
	s.mux.HandleFunc("/help", s.handleHelp)
}

// ensureCSRFToken ensures a CSRF token cookie exists for the request and returns the token.
// If no token exists, generates a new one and sets it as a cookie.
func (s *Server) ensureCSRFToken(w http.ResponseWriter, r *http.Request) string {
	cookie, err := r.Cookie("csrf_token")
	if err == nil && cookie.Value != "" {
		return cookie.Value
	}
	// Generate new token
	token, err := generateCSRFToken()
	if err != nil {
		applog.Warnf("failed to generate CSRF token: %v", err)
		// Fallback to a simple token (less secure but better than nothing)
		token = fmt.Sprintf("%d", time.Now().UnixNano())
	}
	http.SetCookie(w, &http.Cookie{
		Name:     "csrf_token",
		Value:    token,
		Path:     "/",
		MaxAge:   86400 * 7, // 7 days
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   auth.IsHTTPS(r),
	})
	return token
}

// helpers to prepare footer data
type footerEntry struct{ When, Context, Args string }

func (s *Server) footerData(r *http.Request, username string) (show bool, entries []footerEntry, moreURL string, canShowMore bool, returnURL string) {
	// cookie vs config default
	show = s.uiCfg.ShowCommandLog
	if c, err := r.Cookie("cmdlog"); err == nil {
		if c.Value == "off" {
			show = false
		} else if c.Value == "on" {
			show = true
		}
	}
	returnURL = r.URL.Path
	// count
	n := 5
	q := r.URL.Query()
	if q.Get("all") == "1" {
		n = 0
	} else if q.Get("more") == "1" {
		n = 20
	} else {
		canShowMore = true
		// build moreURL preserving query but setting more=1
		vals := r.URL.Query()
		vals.Set("more", "1")
		vals.Del("all")
		moreURL = r.URL.Path + "?" + vals.Encode()
	}
	if !show {
		return
	}
	raw := s.cmdStore.List(username, n)
	entries = make([]footerEntry, 0, len(raw))
	for _, e := range raw {
		ts := e.When.Format("15:04:05")
		entries = append(entries, footerEntry{When: ts, Context: e.Context, Args: ui.JoinArgs(e.Args)})
	}
	return
}

// flash support
// flash is a message that the next page shows once. Task is the number of a new
// task that the message offers to start or open, or "".
type flash struct{ Type, Text, Task string }

const maxFlashCookieLen = 3500

// setFlash stores a message for the next page. typ may end with "#" and the
// number of a new task, see flash.
func (s *Server) setFlash(w http.ResponseWriter, typ, text string) {
	if typ == "" {
		typ = "info"
	}
	// Browsers drop cookies above ~4 KB, so shorten long messages (e.g. stderr output)
	value := url.QueryEscape(typ + "|" + text)
	for runes := []rune(text); len(value) > maxFlashCookieLen && len(runes) > 0; {
		runes = runes[:len(runes)*9/10]
		value = url.QueryEscape(typ + "|" + string(runes) + "...")
	}
	// simple cookie, short-lived
	// not HttpOnly: the page deletes it after showing it
	http.SetCookie(w, &http.Cookie{Name: "flash", Value: value, Path: "/", MaxAge: 5, SameSite: http.SameSiteLaxMode})
}

// MusicToken returns the control token for the music player, if there is one.
// It precedes the message and is separated by a newline.
func (f *flash) MusicToken() string {
	if !strings.HasPrefix(f.Text, "__MUSIC_") {
		return ""
	}
	token, _, _ := strings.Cut(f.Text, "\n")
	return token
}

// Message returns the text to display.
func (f *flash) Message() string {
	return strings.TrimPrefix(strings.TrimPrefix(f.Text, f.MusicToken()), "\n")
}

func (s *Server) getFlash(r *http.Request) *flash {
	c, err := r.Cookie("flash")
	if err != nil || c.Value == "" {
		username, _ := auth.UsernameFromRequest(r)
		if message := s.takeSyncFailure(username); message != "" {
			return &flash{Type: "warning", Text: message}
		}
		if message := s.takeSourceFailure(username); message != "" {
			return &flash{Type: "warning", Text: message}
		}
		return nil
	}
	val, err := url.QueryUnescape(c.Value)
	if err != nil {
		return nil
	}
	parts := strings.SplitN(val, "|", 2)
	f := &flash{}
	if len(parts) == 2 {
		f.Type, f.Task, _ = strings.Cut(parts[0], "#")
		if strings.Trim(f.Task, "0123456789") != "" {
			f.Task = ""
		}
		f.Text = parts[1]
	} else {
		f.Type = "info"
		f.Text = val
	}
	return f
}

// UseSessionKey replaces the random key, so that users stay logged in when the
// app restarts.
func (s *Server) UseSessionKey(key []byte) { s.sessions.Key = key }

// page returns a copy of the layout for the user of the request. The caller
// adds the template "content".
func (s *Server) page(r *http.Request) *template.Template {
	username, _ := auth.UsernameFromRequest(r)
	return template.Must(s.layoutTpl.Clone()).Funcs(template.FuncMap{"currentUser": func() string { return username }})
}

func (s *Server) Handler() http.Handler {
	// Everything except /healthz, /status, /login and publicFiles requires authentication
	protected := http.NewServeMux()
	protected.HandleFunc("/", s.mux.ServeHTTP)

	return securityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" || r.URL.Path == "/status" {
			s.mux.ServeHTTP(w, r)
			return
		}
		if servePublicFile(w, r) {
			return
		}
		if r.URL.Path == "/login" {
			crossOriginProtection(http.HandlerFunc(s.handleLogin)).ServeHTTP(w, r)
			return
		}
		s.authenticate(crossOriginProtection(protected)).ServeHTTP(w, r)
	}))
}
