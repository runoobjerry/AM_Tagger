package config

import (
	"cmp"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"go.yaml.in/yaml/v4"
)

type Paths struct {
	Config     string
	TokenCache string
	Log        string
}

func defaultBaseDir() (string, error) {
	if runtime.GOOS == "darwin" {
		conf, err := os.UserConfigDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(conf, "AM Tagger"), nil
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.Dir(exe), nil
}

func Directories(base string) (Paths, error) {
	if base == "" {
		base = os.Getenv("AM_TAGGER_HOME")
	}
	if base == "" {
		var err error
		base, err = defaultBaseDir()
		if err != nil {
			return Paths{}, err
		}
	}
	runtimeDir := filepath.Join(base, ".runtime")
	return Paths{
		Config:     filepath.Join(base, "config.yaml"),
		TokenCache: filepath.Join(runtimeDir, "token_cache.json"),
		Log:        filepath.Join(runtimeDir, "logs", "app.log"),
	}, nil
}

const (
	ThemeSystem = "system"
	ThemeLight  = "light"
	ThemeDark   = "dark"

	LyricsFormatLRC  = "lrc"
	LyricsFormatTTML = "ttml"
	LyricsFormatBoth = "both"

	LyricsExtraNone            = "none"
	LyricsExtraTranslation     = "translation"
	LyricsExtraTransliteration = "transliteration"
	LyricsExtraBoth            = "both"
)

var (
	Fields        = []string{"title", "artist", "album", "album_artist", "composer", "genre", "date", "track", "disc", "isrc", "upc", "label", "copyright", "cover", "lyrics", "credits"}
	Columns       = []string{"filename", "title", "artist", "album", "album_artist", "genre", "year", "track", "track_total", "disc", "disc_total"}
	Themes        = []string{ThemeSystem, ThemeLight, ThemeDark}
	LyricsFormats = []string{LyricsFormatLRC, LyricsFormatTTML, LyricsFormatBoth}
	LyricsExtras  = []string{LyricsExtraNone, LyricsExtraTranslation, LyricsExtraTransliteration, LyricsExtraBoth}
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

func ResolveLyricsLocale(lyricsLocale, locale string) string {
	return cmp.Or(strings.TrimSpace(lyricsLocale), strings.TrimSpace(locale))
}

func (s Settings) EffectiveLyricsLocale() string {
	return ResolveLyricsLocale(s.LyricsLocale, s.Locale)
}

func Defaults() Settings {
	s := Settings{
		Theme:          ThemeSystem,
		Language:       "zh-CN",
		Region:         "sg",
		Locale:         "zh-Hans-CN",
		Template:       "{track:02d} - {title}",
		Format:         LyricsFormatLRC,
		LyricsSyllable: true,
		LyricsLocale:   "",
		LyricsExtra:    LyricsExtraTranslation,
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
	return s, nil
}

func Save(path string, s Settings) error {
	data, err := yaml.Marshal(s)
	if err != nil {
		return err
	}
	return writeAtomic(path, data)
}

func LoadJSON(path string, dst any) error {
	data, err := os.ReadFile(path) //nolint:gosec // G304: path is a resolved local runtime file path
	if err != nil {
		return err
	}
	return json.Unmarshal(data, dst)
}

func SaveJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(path, append(data, '\n'))
}

func writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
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
