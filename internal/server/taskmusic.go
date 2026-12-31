package server

import (
	"errors"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/elpatron68/dstask-ui/internal/auth"
	"github.com/elpatron68/dstask-ui/internal/dstask"
	applog "github.com/elpatron68/dstask-ui/internal/log"
	"github.com/elpatron68/dstask-ui/internal/music"
)

const defaultMusicVolume = 0.8

// musicFieldsTemplate holds the music fields of the new and edit task forms.
const musicFieldsTemplate = `<details class="music"{{if .MusicURL}} open{{end}}>
    <summary>Music (radio station)</summary>
    {{if .Stations}}<div id="music_known"><label>Previous stations:
      <select id="music_select">
        <option value="">Select…</option>
        {{range .Stations}}<option value="{{.URL}}" data-name="{{.Name}}">{{if .Name}}{{.Name}}{{else}}{{.URL}}{{end}}</option>
        {{end}}</select></label>
      <button type="button" id="music_forget" title="Tasks with this station keep it" hidden>Remove from this list</button></div>{{end}}
    <div><label>Name: <input name="music_name" value="{{.MusicName}}" placeholder="Station name"></label>
      <button type="button" id="music_search">Search</button></div>
    <div><label>Stream URL: <input name="music_url" value="{{.MusicURL}}" style="width:60%" placeholder="https://…"></label></div>
    <div><button type="button" id="music_remove"{{if not .MusicURL}} hidden{{end}}>Remove station from task</button>
      <small id="music_note" hidden>The station is removed when you save the task.</small></div>
    <ul id="music_results" class="results"></ul>
  </details>
  <script>
  (function(){
    var name = document.querySelector('input[name="music_name"]');
    var url  = document.querySelector('input[name="music_url"]');
    var ul   = document.getElementById('music_results');
    var known = document.getElementById('music_select');
    var forget = document.getElementById('music_forget');
    var remove = document.getElementById('music_remove');
    var note = document.getElementById('music_note');
    var saved = url.value !== '';
    function update(){
      var empty = !url.value.trim();
      remove.hidden = empty;
      note.hidden = !(saved && empty);
      if(known){
        // Shows the current station, if it is in the list
        known.value = url.value.trim();
        if(known.selectedIndex < 0) known.value = '';
        forget.hidden = !known.value;
      }
    }
    function set(n, u){ name.value = n; url.value = u; ul.textContent = ''; update(); }
    remove.addEventListener('click', function(){ set('', ''); });
    url.addEventListener('input', update);
    if(known){
      known.addEventListener('change', function(){
        var o = known.options[known.selectedIndex];
        if(o.value) set(o.dataset.name, o.value); else update();
      });
      forget.addEventListener('click', function(){
        var o = known.options[known.selectedIndex];
        fetch('/music/stations/forget', {method: 'POST', credentials: 'same-origin', body: new URLSearchParams({url: o.value})})
          .then(function(r){
            if(!r.ok) throw new Error(r.status);
            o.remove();
            if(known.options.length < 2) document.getElementById('music_known').hidden = true;
            update();
          })
          .catch(function(){ alert('The station could not be removed from the list.'); });
      });
    }
    update();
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
            li.onclick = function(){ set(st.name || '', u); };
            ul.appendChild(li);
          });
          if(!ul.childElementCount){ ul.textContent = 'No results'; }
        })
        .catch(function(){ ul.textContent = 'Search failed'; });
    }
    document.getElementById('music_search').addEventListener('click', search);
    // Enter searches instead of saving the task
    name.addEventListener('keydown', function(e){ if(e.key === 'Enter'){ e.preventDefault(); search(); } });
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

// taskUUIDs returns the UUIDs of all unresolved tasks by their number,
// regardless of the context. The command is show-open or show-templates.
func (s *Server) taskUUIDs(username, command string) (map[string]string, error) {
	res := s.runner.Run(username, 5*time.Second, command, "--")
	if err := resultError(res); err != nil {
		return nil, err
	}
	tasks, ok := decodeTasksJSONFlexible(res.Stdout)
	if !ok {
		return nil, errors.New("unexpected output of dstask " + command)
	}
	uuids := map[string]string{}
	for _, t := range tasks {
		if id, uuid := str(firstOf(t, "id", "ID")), str(firstOf(t, "uuid", "UUID")); id != "" && uuid != "" {
			uuids[id] = uuid
		}
	}
	return uuids, nil
}

// taskUUID returns the UUID of a task given by number or UUID, or "".
func (s *Server) taskUUID(username, id string) string {
	if dstask.IsUUID(id) {
		return id
	}
	uuids, err := s.taskUUIDs(username, "show-open")
	if err != nil {
		applog.Warnf("task %s not found for %s: %v", id, username, err)
	}
	return uuids[id]
}

// loadMusic returns the stations of the user by task UUID.
func (s *Server) loadMusic(username string) (*music.Map, error) {
	s.musicMu.Lock()
	defer s.musicMu.Unlock()
	return s.loadMusicLocked(username)
}

// updateMusic changes the stations of the user. They are saved if change
// returns true.
func (s *Server) updateMusic(username string, change func(m *music.Map) bool) error {
	defer s.runner.Lock(username)() // before musicMu: a sync must not block pages
	s.musicMu.Lock()
	defer s.musicMu.Unlock()
	m, err := s.loadMusicLocked(username)
	if err != nil {
		return err
	}
	tasks, stations := maps.Clone(m.Tasks), m.Stations
	if !change(m) {
		return nil
	}
	if m.Stations == nil {
		m.Stations = stations // PUT /music/map without the list
	}
	m.Track(tasks)
	_, err = music.SaveForUser(s.cfg, username, m)
	return err
}

// loadMusicLocked also converts stations that v0.4.1 and older stored by task
// number. This is saved at once, even for a GET request, because dstask may
// give the number to another task later.
func (s *Server) loadMusicLocked(username string) (*music.Map, error) {
	m, _, err := music.LoadForUser(s.cfg, username)
	if err != nil {
		return nil, err
	}
	var numbers []string
	for id := range m.Tasks {
		if !dstask.IsUUID(id) {
			numbers = append(numbers, id)
		}
	}
	if len(numbers) == 0 {
		return m, nil
	}
	uuids, err := s.taskUUIDs(username, "show-open")
	if err != nil {
		applog.Warnf("converting stations failed for %s: %v", username, err)
		return m, nil
	}
	templates, err := s.taskUUIDs(username, "show-templates")
	if err != nil {
		applog.Warnf("converting stations failed for %s: %v", username, err)
		return m, nil
	}
	for id, uuid := range templates {
		uuids[id] = uuid
	}
	for _, id := range numbers {
		station := m.Tasks[id]
		delete(m.Tasks, id)
		uuid, found := uuids[id]
		if !found {
			m.Remember(station)
			applog.Infof("station %q dropped: task %s of %s no longer exists", station.Name, id, username)
			continue
		}
		if _, exists := m.Tasks[uuid]; !exists {
			m.Tasks[uuid] = station
		}
	}
	m.Version = music.Version
	if _, err := music.SaveForUser(s.cfg, username, m); err != nil {
		applog.Warnf("saving converted stations failed for %s: %v", username, err)
	}
	return m, nil
}

// saveTaskMusic stores the station from the task form. An empty address removes
// it; without that field, nothing changes.
func (s *Server) saveTaskMusic(username, uuid string, form url.Values) error {
	if !form.Has("music_url") {
		return nil
	}
	return s.updateMusic(username, func(m *music.Map) bool {
		old := m.Tasks[uuid]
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
		case station.URL != "":
			m.Tasks[uuid] = station
			return station != old
		case old.Type == "radio":
			delete(m.Tasks, uuid)
			return true
		}
		return false
	})
}

// knownStations returns the stations for the selection in the task forms.
func (s *Server) knownStations(username string) []music.KnownStation {
	m, err := s.loadMusic(username)
	if err != nil {
		applog.Warnf("loading music map failed for %s: %v", username, err)
		return nil
	}
	return m.Known()
}

// handleForgetStation removes a station from the selection in the task forms.
func (s *Server) handleForgetStation(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	username, _ := auth.UsernameFromRequest(r)
	found := false
	err := s.updateMusic(username, func(m *music.Map) bool {
		found = m.Hide(r.PostFormValue("url"))
		return found
	})
	switch {
	case err != nil:
		http.Error(w, err.Error(), http.StatusInternalServerError)
	case !found:
		http.Error(w, "not found", http.StatusNotFound)
	default:
		s.autoSync(username)
		w.WriteHeader(http.StatusNoContent)
	}
}

// musicActions are the task actions that the player follows.
var musicActions = []string{"start", "stop", "done", "remove"}

// musicTasks returns the UUIDs of the tasks by number if the player may have
// to follow the action. Call it before the action: afterwards, a completed
// task has no number anymore.
func (s *Server) musicTasks(username, action string) map[string]string {
	if !slices.Contains(musicActions, action) {
		return nil
	}
	if m, err := s.loadMusic(username); err != nil || len(m.Tasks) == 0 {
		return nil
	}
	uuids, err := s.taskUUIDs(username, "show-open")
	if err != nil {
		applog.Warnf("the player cannot follow %s for %s: %v", action, username, err)
	}
	return uuids
}

// musicToken returns the flash token that makes the player follow a task
// action, or "". The tasks are given by UUID. The layout's JavaScript parses it.
func (s *Server) musicToken(username, action string, uuids ...string) string {
	if !slices.Contains(musicActions, action) {
		return ""
	}
	m, err := s.loadMusic(username)
	if err != nil {
		applog.Warnf("loading music map failed for %s: %v", username, err)
		return ""
	}
	var stations []string
	for _, id := range uuids {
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

func musicStopToken(uuids ...string) string {
	return "__MUSIC_STOP__|id=" + strings.Join(uuids, ",")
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
	m, err := s.loadMusic(username)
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
			id := str(firstOf(task, "uuid", "UUID"))
			if t, ok := m.Tasks[id]; ok && t.Type == "radio" && t.URL != "" {
				writeJSON(w, map[string]any{"id": id, "name": t.Name, "url": t.URL})
				return
			}
		}
	}
	w.WriteHeader(http.StatusNoContent)
}
