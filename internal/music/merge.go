package music

import (
	"os"

	"gopkg.in/yaml.v3"
)

// FileName is the name of the station file in the task repository.
const FileName = "music-map.yaml"

// MergeFiles merges the changes that two computers made to the station file.
// The arguments are those of a Git merge driver: the common ancestor, which may
// be empty, our version, which receives the result, and the other version.
func MergeFiles(basePath, oursPath, theirsPath string) error {
	var maps [3]Map
	for i, path := range []string{basePath, oursPath, theirsPath} {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if err := yaml.Unmarshal(data, &maps[i]); err != nil {
			return err
		}
	}
	out, err := yaml.Marshal(merge(maps[0], maps[1], maps[2]))
	if err != nil {
		return err
	}
	return os.WriteFile(oursPath, out, 0o644)
}

// merge keeps the changes of both sides. If both changed the same setting, ours
// wins. A station removed on one side and changed on the other is kept.
func merge(base, ours, theirs Map) Map {
	merged := Map{
		Version:       max(ours.Version, theirs.Version),
		DefaultVolume: pick(base.DefaultVolume, ours.DefaultVolume, theirs.DefaultVolume),
		Tasks:         map[string]TaskMusic{},
	}
	for _, tasks := range []map[string]TaskMusic{ours.Tasks, theirs.Tasks} {
		for id := range tasks {
			b, inBase := base.Tasks[id]
			o, inOurs := ours.Tasks[id]
			t, inTheirs := theirs.Tasks[id]
			switch {
			case inOurs && inTheirs:
				merged.Tasks[id] = mergeStation(b, o, t)
			case inOurs && !(inBase && o == b):
				merged.Tasks[id] = o
			case inTheirs && !(inBase && t == b):
				merged.Tasks[id] = t
			}
		}
	}
	for _, stations := range []map[string]Station{ours.Stations, theirs.Stations} {
		for url := range stations {
			o, inOurs := ours.Stations[url]
			t, inTheirs := theirs.Stations[url]
			switch {
			case inOurs && inTheirs:
				o = pick(base.Stations[url], o, t)
			case inTheirs:
				o = t
			}
			merged.set(url, o)
		}
	}
	return merged
}

func mergeStation(base, ours, theirs TaskMusic) TaskMusic {
	// Name and address belong together
	source := func(t TaskMusic) TaskMusic {
		return TaskMusic{Type: t.Type, Name: t.Name, URL: t.URL, Path: t.Path}
	}
	merged := pick(source(base), source(ours), source(theirs))
	merged.Volume = pick(base.Volume, ours.Volume, theirs.Volume)
	merged.Muted = pick(base.Muted, ours.Muted, theirs.Muted)
	merged.Shuffle = pick(base.Shuffle, ours.Shuffle, theirs.Shuffle)
	return merged
}

// pick returns the value that was changed since base, preferably ours.
func pick[T comparable](base, ours, theirs T) T {
	if ours == base {
		return theirs
	}
	return ours
}
