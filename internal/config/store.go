package config

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"

	"gopkg.in/yaml.v3"
)

type Paths struct{ Config, Cache, Logs string }

func Directories(base string) (Paths, error) {
	if base == "" {
		base = os.Getenv("AM_TAGGER_HOME")
	}
	if base != "" {
		return Paths{filepath.Join(base, "config"), filepath.Join(base, "cache"), filepath.Join(base, "logs")}, nil
	}
	conf, err := os.UserConfigDir()
	if err != nil {
		return Paths{}, err
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return Paths{}, err
	}
	logs := filepath.Join(cache, "AM Tagger", "Logs")
	cache = filepath.Join(cache, "AM Tagger")
	if runtime.GOOS == "darwin" {
		logs = filepath.Join(filepath.Dir(filepath.Dir(cache)), "Logs", "AM Tagger")
	} else {
		cache = filepath.Join(cache, "Cache")
	}
	return Paths{filepath.Join(conf, "AM Tagger"), cache, logs}, nil
}

var (
	Fields  = []string{"title", "artist", "album", "album_artist", "composer", "genre", "date", "track", "disc", "isrc", "upc", "label", "copyright", "cover", "lyrics", "credits"}
	Columns = []string{"filename", "title", "artist", "album", "album_artist", "genre", "year", "track", "track_total", "disc", "disc_total"}
)

type Settings struct {
	Theme, Language, Region, Locale      string
	MediaUserToken                       string `yaml:"mediaUserToken"`
	Rename, Download, Clear, SkipConfirm bool
	Template, Format                     string
	LyricsSyllable                       bool   `yaml:"lyricsSyllable"`
	LyricsLocale                         string `yaml:"lyricsLocale"`
	LyricsExtra                          string `yaml:"lyricsExtra"`
	LyricsReplace                        bool   `yaml:"lyricsReplace"`
	Fields, Columns                      map[string]bool
}

func Defaults() Settings {
	s := Settings{
		Theme:          "system",
		Language:       "zh-CN",
		Region:         "sg",
		Locale:         "zh-Hans-CN",
		Template:       "{track:02d} - {title}",
		Format:         "lrc",
		LyricsSyllable: true,
		LyricsLocale:   "",
		LyricsExtra:    "translation",
		LyricsReplace:  true,
		Fields:         map[string]bool{},
		Columns:        map[string]bool{},
	}
	for _, k := range Fields {
		s.Fields[k] = true
	}
	for i, k := range Columns {
		s.Columns[k] = i < 3
	}
	return s
}

func Load(path string) (Settings, error) {
	s := Defaults()
	b, err := os.ReadFile(path) //nolint:gosec // G304: path is the resolved local config file path
	if errors.Is(err, os.ErrNotExist) {
		return s, Save(path, s)
	}
	if err != nil {
		return s, err
	}
	// YAML type errors may quote the credential value.
	if yaml.Unmarshal(b, &s) != nil || s.Fields == nil || s.Columns == nil {
		return Settings{}, errors.New("invalid configuration")
	}
	if s.Format == "txt" {
		s.Format = "lrc"
	}
	return s, nil
}

func Save(path string, value any) error {
	data, err := yaml.Marshal(value)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err = os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".am-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	_, err = f.Write(data)
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
