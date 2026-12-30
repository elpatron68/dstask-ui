package server

import (
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/elpatron68/dstask-ui/internal/auth"
	applog "github.com/elpatron68/dstask-ui/internal/log"
	"github.com/elpatron68/dstask-ui/internal/music"
)

const defaultMusicVolume = 0.8

// musicFieldsTemplate holds the music fields of the new and edit task forms.
const musicFieldsTemplate = `<details class="music"{{if .MusicURL}} open{{end}}>
    <summary>Music (radio station)</summary>
    <div><label>Type:
      <select name="music_type">
        <option value="">(none)</option>
        <option value="radio"{{if eq .MusicType "radio"}} selected{{end}}>radio</option>
      </select>
    </label></div>
    <div><label>Name: <input name="music_name" value="{{.MusicName}}" placeholder="Station name"></label>
      <button type="button" id="music_search">Search</button></div>
    <div><label>Stream URL: <input name="music_url" value="{{.MusicURL}}" style="width:60%" placeholder="https://…"></label></div>
    <ul id="music_results" class="results"></ul>
  </details>
  <script>
  (function(){
    var type = document.querySelector('select[name="music_type"]');
    var name = document.querySelector('input[name="music_name"]');
    var url  = document.querySelector('input[name="music_url"]');
    var ul   = document.getElementById('music_results');
    function search(){
      var q = name.value.trim(); if(!q) return;
      ul.textContent = 'Searching…';
      fetch('/music/search?q='+encodeURIComponent(q))
        .then(function(r){ if(!r.ok) throw new Error(r.status); return r.json(); })
        .then(function(stations){
          ul.textContent = '';
          (stations||[]).forEach(function(st){
            var u = st.url_resolved || st.url;
            if(!u) return;
            var li = document.createElement('li');
            li.textContent = (st.name || '(no name)') + ' — ' + u;
            li.onclick = function(){ type.value = 'radio'; name.value = st.name || ''; url.value = u; ul.textContent = ''; };
            ul.appendChild(li);
          });
          if(!ul.childElementCount){ ul.textContent = 'No results'; }
        })
        .catch(function(){ ul.textContent = 'Search failed'; });
    }
    document.getElementById('music_search').addEventListener('click', search);
    // Enter searches instead of saving the task
    name.addEventListener('keydown', function(e){ if(e.key === 'Enter'){ e.preventDefault(); search(); } });
    // A station without type would not be saved
    url.addEventListener('input', function(){ if(url.value.trim()) type.value = 'radio'; });
  })();
  </script>`

var addedTaskRe = regexp.MustCompile(`(?m)^Added (\d+):`)

// addedTaskID returns the ID of the new task from the output of dstask add.
func addedTaskID(out string) string {
	if m := addedTaskRe.FindStringSubmatch(stripANSI(out)); m != nil {
		return m[1]
	}
	return ""
}

// saveTaskMusic stores the station from the task form. For a new task, a
// station of an earlier task is discarded, because dstask reuses IDs.
func (s *Server) saveTaskMusic(username, id string, form url.Values, isNew bool) error {
	m, _, err := music.LoadForUser(s.cfg, username)
	if err != nil {
		return err
	}
	old, exists := m.Tasks[id]
	if isNew && exists {
		delete(m.Tasks, id)
		old = music.TaskMusic{}
	}
	kind := strings.TrimSpace(form.Get("music_type"))
	station := music.TaskMusic{
		Type:   "radio",
		Name:   strings.TrimSpace(form.Get("music_name")),
		URL:    strings.TrimSpace(form.Get("music_url")),
		Volume: old.Volume,
		Muted:  old.Muted,
	}
	if station.Volume == 0 {
		station.Volume = defaultMusicVolume
	}
	switch {
	case station.URL != "" && (kind == "radio" || kind == "" && old.Type == ""):
		m.Tasks[id] = station
	case kind == "" && old.Type == "radio":
		delete(m.Tasks, id)
	default:
		if !(isNew && exists) {
			return nil // nothing to change
		}
	}
	_, err = music.SaveForUser(s.cfg, username, m)
	return err
}

// musicToken returns the flash token that makes the player follow a task
// action, or "". The layout's JavaScript parses it.
func (s *Server) musicToken(username, action string, ids ...string) string {
	if !slices.Contains([]string{"start", "stop", "done", "remove"}, action) {
		return ""
	}
	m, _, err := music.LoadForUser(s.cfg, username)
	if err != nil {
		applog.Warnf("loading music map failed for %s: %v", username, err)
		return ""
	}
	var stations []string
	for _, id := range ids {
		if t, ok := m.Tasks[id]; ok && t.Type == "radio" && t.URL != "" {
			stations = append(stations, id)
		}
	}
	if len(stations) == 0 {
		return ""
	}
	if action != "start" {
		return musicStopToken(stations...)
	}
	id := stations[0]
	t := m.Tasks[id]
	token := "__MUSIC_START__" + strings.ReplaceAll(t.Name, "|", "/") + "|" + t.URL + "|id=" + id + "|vol=" + strconv.FormatFloat(stationVolume(t), 'f', 2, 32)
	if t.Muted {
		return token + "|muted=1"
	}
	return token + "|muted=0"
}

func musicStopToken(ids ...string) string {
	return "__MUSIC_STOP__|id=" + strings.Join(ids, ",")
}

// stationVolume returns the volume of a station. Earlier versions did not store it.
func stationVolume(t music.TaskMusic) float64 {
	if t.Volume == 0 {
		return defaultMusicVolume
	}
	return t.Volume
}

// withMusicToken puts the token in front of a flash message.
func withMusicToken(token, msg string) string {
	if token == "" {
		return msg
	}
	return token + "\n" + msg
}

// handleActiveMusic returns the station of the first running task that has one.
func (s *Server) handleActiveMusic(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	username, _ := auth.UsernameFromRequest(r)
	m, _, err := music.LoadForUser(s.cfg, username)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if len(m.Tasks) > 0 {
		res := s.runner.Run(username, 5*time.Second, "show-active")
		if err := resultError(res); err != nil {
			applog.Warnf("show-active failed: %v", err)
			http.Error(w, "dstask failed", http.StatusBadGateway)
			return
		}
		tasks, _ := decodeTasksJSONFlexible(res.Stdout)
		for _, task := range tasks {
			id := str(firstOf(task, "id", "ID"))
			if t, ok := m.Tasks[id]; ok && t.Type == "radio" && t.URL != "" {
				writeJSON(w, map[string]any{"id": id, "name": t.Name, "url": t.URL})
				return
			}
		}
	}
	w.WriteHeader(http.StatusNoContent)
}
