package source

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	applog "github.com/elpatron68/dstask-ui/internal/log"
)

// Plugins are programs that connect further services. Each request starts the
// program once: a JSON object on stdin is answered by one on stdout. The
// protocol is described in docs/plugins.md.
const (
	pluginProtocol  = 1
	pluginPrefix    = "plugin:" // of Type.ID and Config.Type
	pluginProgram   = "dstask-web-source-"
	describeTimeout = 15 * time.Second
	pluginTimeout   = 2 * time.Minute
)

var (
	pluginName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)
	fieldID    = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)
)

// Field is a setting that a plugin asks the user for.
type Field struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Secret   bool   `json:"secret"`
	Required bool   `json:"required"`
	// Key fields identify the account. They cannot be changed later.
	Key bool `json:"key"`
}

type pluginRequest struct {
	Protocol  int               `json:"protocol"`
	Operation string            `json:"operation"` // describe, list, get or set_done
	Fields    map[string]string `json:"fields,omitempty"`
	Items     []pluginRef       `json:"items,omitempty"` // get
	Item      *pluginRef        `json:"item,omitempty"`  // set_done
	Done      *bool             `json:"done,omitempty"`  // set_done
}

type pluginRef struct {
	ID  string `json:"id"`
	Ref string `json:"ref,omitempty"`
}

type pluginItem struct {
	pluginRef
	URL      string `json:"url"`
	Title    string `json:"title"`
	Body     string `json:"body"`
	Project  string `json:"project"`
	List     string `json:"list"`
	Created  string `json:"created"`
	Due      string `json:"due"`
	Done     bool   `json:"done"`
	ReadOnly bool   `json:"read_only"`
	Repeats  bool   `json:"repeats"`
}

var (
	pluginsMu sync.RWMutex
	plugins   []Type
)

// AllTypes returns the built-in types and those of plugins.
func AllTypes() []Type {
	pluginsMu.RLock()
	defer pluginsMu.RUnlock()
	return append(slices.Clone(Types), plugins...)
}

// LoadPlugins finds the plugins in a directory and adds those that are given as
// commands by name. Only the owner of the computer can define them: commands
// must never come from the web interface.
func LoadPlugins(dir string, commands map[string][]string) {
	found := map[string][]string{}
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		applog.Warnf("reading the plugins failed: %v", err)
	}
	for _, e := range entries {
		name, ok := strings.CutPrefix(e.Name(), pluginProgram)
		if !ok {
			continue
		}
		if runtime.GOOS == "windows" {
			// Batch files would be started by a shell
			if name, ok = strings.CutSuffix(name, ".exe"); !ok {
				continue
			}
		}
		path := filepath.Join(dir, e.Name())
		st, err := os.Stat(path)
		if err != nil || !st.Mode().IsRegular() || runtime.GOOS != "windows" && st.Mode()&0o111 == 0 {
			applog.Warnf("plugin %s ignored: it is not an executable file", path)
			continue
		}
		found[name] = []string{path}
	}
	for name, command := range commands {
		found[name] = command
	}

	var mu sync.Mutex
	var wg sync.WaitGroup
	var types []Type
	for name, command := range found {
		wg.Add(1)
		go func(name string, command []string) {
			defer wg.Done()
			t, err := describePlugin(name, command)
			if err != nil {
				applog.Warnf("plugin %q is not available: %v", name, err)
				return
			}
			applog.Infof("plugin %q loaded: %s", name, t.Name)
			mu.Lock()
			defer mu.Unlock()
			types = append(types, t)
		}(name, command)
	}
	wg.Wait()
	slices.SortFunc(types, func(a, b Type) int { return strings.Compare(a.ID, b.ID) })
	pluginsMu.Lock()
	defer pluginsMu.Unlock()
	plugins = types
}

func describePlugin(name string, command []string) (Type, error) {
	if !pluginName.MatchString(name) {
		return Type{}, errors.New("the name may only contain a-z, 0-9 and -")
	}
	if len(command) == 0 || command[0] == "" {
		return Type{}, errors.New("the command is missing")
	}
	ctx, cancel := context.WithTimeout(context.Background(), describeTimeout)
	defer cancel()
	var d struct {
		Protocol int     `json:"protocol"`
		Name     string  `json:"name"`
		Help     string  `json:"help"`
		HelpURL  string  `json:"help_url"`
		ReadOnly bool    `json:"read_only"`
		Fields   []Field `json:"fields"`
	}
	p := &plugin{name: name, command: command}
	if err := p.call(ctx, pluginRequest{Operation: "describe"}, &d); err != nil {
		return Type{}, err
	}
	if d.Protocol != pluginProtocol {
		return Type{}, fmt.Errorf("it uses protocol %d, this version supports %d", d.Protocol, pluginProtocol)
	}
	seen := map[string]bool{}
	for i, f := range d.Fields {
		if !fieldID.MatchString(f.ID) || seen[f.ID] {
			return Type{}, fmt.Errorf("invalid field %q", f.ID)
		}
		if f.Key && (f.Secret || !f.Required) {
			return Type{}, fmt.Errorf("the key field %q must be required and not secret", f.ID)
		}
		seen[f.ID] = true
		if f.Label == "" {
			d.Fields[i].Label = f.ID
		}
	}
	t := Type{ID: pluginPrefix + name, Name: shorten(strings.TrimSpace(withoutControl(d.Name)), 60), TokenHint: shorten(d.Help, 1000), Fields: d.Fields, ReadOnly: d.ReadOnly}
	if t.Name == "" {
		t.Name = name
	}
	if strings.HasPrefix(d.HelpURL, "https://") {
		t.HelpURL = d.HelpURL
	}
	t.open = func(c Config) (Provider, error) {
		return &plugin{name: name, command: command, config: c, fields: t.Fields, readOnly: t.ReadOnly}, nil
	}
	return t, nil
}

// SetFields takes over the settings for a plugin. An empty secret keeps the
// previous one, and so do key fields once the source exists.
func (c *Config) SetFields(value func(id string) string) error {
	t := TypeOf(c.Type)
	if t == nil || !t.IsPlugin() {
		return errors.New("the plugin is not available")
	}
	isNew := c.Fields == nil
	fields, key := map[string]string{}, []string{}
	for _, f := range t.Fields {
		v := strings.TrimSpace(value(f.ID))
		if !isNew && (f.Key || f.Secret && v == "") {
			v = c.Fields[f.ID]
		}
		if v == "" && f.Required {
			return fmt.Errorf("please fill in %q", f.Label)
		}
		if v != "" {
			fields[f.ID] = v
		}
		if f.Key {
			key = append(key, v)
		}
	}
	c.Fields = fields
	if isNew {
		c.User = strings.Join(key, "\n")
	}
	return nil
}

// plugin is the connection to a service through a program.
type plugin struct {
	name     string
	command  []string
	config   Config
	fields   []Field
	readOnly bool
}

// limitedBuffer fails if a program writes too much.
type limitedBuffer struct {
	buf  bytes.Buffer // not embedded: io.Copy would use its ReadFrom, without a limit
	max  int
	full bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.buf.Len()+len(p) > b.max {
		b.full = true
		return 0, errors.New("too much output")
	}
	return b.buf.Write(p)
}

func (p *plugin) call(ctx context.Context, request pluginRequest, answer any) error {
	ctx, cancel := context.WithTimeout(ctx, pluginTimeout)
	defer cancel()
	request.Protocol = pluginProtocol
	if request.Operation != "describe" {
		request.Fields = p.config.Fields
	}
	in, err := json.Marshal(request)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, p.command[0], p.command[1:]...)
	cmd.WaitDelay = 5 * time.Second // for programs that the plugin has started
	for _, v := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(v), "DSTWEB_") { // such as the password
			cmd.Env = append(cmd.Env, v)
		}
	}
	out, messages := &limitedBuffer{max: maxResponse}, &limitedBuffer{max: 64 << 10}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(in), out, io.MultiWriter(ignoreErrors{messages})
	err = cmd.Run()
	if text := p.withoutSecrets(strings.TrimSpace(messages.buf.String())); text != "" {
		applog.Infof("plugin %q: %s", p.name, shorten(text, 2000))
	}
	var failure struct {
		Error string `json:"error"`
	}
	parseErr := json.Unmarshal(out.buf.Bytes(), &failure)
	switch {
	case ctx.Err() != nil:
		return errors.New("the plugin did not answer in time")
	case parseErr == nil && failure.Error != "":
		return errors.New(p.withoutSecrets(shorten(strings.Join(strings.Fields(withoutControl(failure.Error)), " "), 300)))
	case out.full:
		return errors.New("the plugin returned too much output")
	case err != nil && !errors.Is(err, exec.ErrWaitDelay):
		return fmt.Errorf("the plugin failed (%w), see the log of the app", err)
	case parseErr != nil:
		return errors.New("the plugin did not answer with a JSON object")
	}
	if err := json.Unmarshal(out.buf.Bytes(), answer); err != nil {
		return fmt.Errorf("unexpected answer of the plugin: %w", err)
	}
	return nil
}

// ignoreErrors drops what does not fit, so that the program is not disturbed.
type ignoreErrors struct{ w io.Writer }

func (i ignoreErrors) Write(p []byte) (int, error) {
	_, _ = i.w.Write(p)
	return len(p), nil
}

func (p *plugin) withoutSecrets(text string) string {
	for _, f := range p.fields {
		if v := p.config.Fields[f.ID]; f.Secret && v != "" {
			text = strings.ReplaceAll(text, v, "***")
		}
	}
	return text
}

func (p *plugin) items(ctx context.Context, request pluginRequest) ([]Item, error) {
	var answer struct {
		Items *[]pluginItem `json:"items"`
	}
	if err := p.call(ctx, request, &answer); err != nil {
		return nil, err
	}
	if answer.Items == nil {
		return nil, errors.New("the plugin did not return a list of items")
	}
	var items []Item
	seen := map[string]bool{}
	for _, i := range *answer.Items {
		if i.ID == "" || len(i.ID) > 1000 || seen[i.ID] {
			return nil, fmt.Errorf("the plugin returned an item with an invalid or repeated ID %q", shorten(i.ID, 100))
		}
		seen[i.ID] = true
		it := Item{ID: i.ID, Ref: i.Ref, Title: i.Title, Body: i.Body, Project: i.Project, List: i.List, Done: i.Done,
			ReadOnly: i.ReadOnly || p.readOnly, Repeats: i.Repeats}
		if it.Ref == "" {
			it.Ref = i.ID
		}
		if strings.HasPrefix(i.URL, "https://") || strings.HasPrefix(i.URL, "http://") {
			it.URL = i.URL
		}
		var err error
		if it.Created, err = pluginTime(i.Created); err == nil {
			it.Due, err = pluginTime(i.Due)
		}
		if err != nil {
			return nil, fmt.Errorf("the plugin returned an invalid date for %q", shorten(i.Title, 100))
		}
		items = append(items, it)
	}
	return items, nil
}

// pluginTime accepts a day or a time with time zone.
func pluginTime(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	if t, err := time.ParseInLocation("2006-01-02", s, time.Local); err == nil {
		return t, nil
	}
	return time.Parse(time.RFC3339, s)
}

func (p *plugin) List(ctx context.Context) ([]Item, error) {
	items, err := p.items(ctx, pluginRequest{Operation: "list"})
	return slices.DeleteFunc(items, func(it Item) bool { return it.Done }), err
}

func (p *plugin) Get(ctx context.Context, known []Item) ([]Item, error) {
	request := pluginRequest{Operation: "get"}
	asked := map[string]bool{}
	for _, k := range known {
		request.Items = append(request.Items, pluginRef{ID: k.ID, Ref: k.Ref})
		asked[k.ID] = true
	}
	if len(request.Items) == 0 {
		return nil, nil
	}
	items, err := p.items(ctx, request)
	return slices.DeleteFunc(items, func(it Item) bool { return !asked[it.ID] }), err
}

func (p *plugin) SetDone(ctx context.Context, item Item, done bool) error {
	var answer struct {
		Done *bool `json:"done"`
	}
	err := p.call(ctx, pluginRequest{Operation: "set_done", Item: &pluginRef{ID: item.ID, Ref: item.Ref}, Done: &done}, &answer)
	if err == nil && (answer.Done == nil || *answer.Done != done) {
		err = errors.New("the plugin did not confirm the change")
	}
	return err
}
