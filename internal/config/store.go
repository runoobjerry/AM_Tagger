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
	dir := filepath.Dir(exe)
	if os.Getenv("MYGO_ENV") == "development" {
		return filepath.Join(dir, ".dev-data"), nil
	}
	return dir, nil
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

	LangEN = "en-US"
	LangZH = "zh-CN"

	LyricsFormatLRC  = "lrc"
	LyricsFormatTTML = "ttml"
	LyricsFormatBoth = "both"

	LyricsExtraNone            = "none"
	LyricsExtraTranslation     = "translation"
	LyricsExtraTransliteration = "transliteration"
	LyricsExtraBoth            = "both"

	FieldTitle         = "title"
	FieldArtist        = "artist"
	FieldAlbum         = "album"
	FieldAlbumArtist   = "album_artist"
	FieldComposer      = "composer"
	FieldGenre         = "genre"
	FieldDate          = "date"
	FieldTrack         = "track"
	FieldDisc          = "disc"
	FieldISRC          = "isrc"
	FieldUPC           = "upc"
	FieldLabel         = "label"
	FieldCopyright     = "copyright"
	FieldAdvisory      = "advisory"
	FieldITunesIDs     = "itunes_ids"
	FieldCover         = "cover"
	FieldLyrics        = "lyrics"
	FieldCredits       = "credits"
	FieldITunesAlbumID = "itunes_album_id"

	ColumnFilename   = "filename"
	ColumnYear       = "year"
	ColumnTrackTotal = "track_total"
	ColumnDiscTotal  = "disc_total"
	ColumnFormat     = "format"
)

var (
	Fields = []string{
		FieldTitle, FieldArtist, FieldAlbum, FieldAlbumArtist,
		FieldComposer, FieldGenre, FieldDate, FieldTrack,
		FieldDisc, FieldISRC, FieldUPC, FieldLabel,
		FieldCopyright, FieldAdvisory, FieldITunesIDs,
		FieldCover, FieldLyrics, FieldCredits,
	}
	Columns = []string{
		ColumnFilename, FieldTitle, FieldArtist, FieldAlbum,
		FieldAlbumArtist, FieldGenre, ColumnYear, FieldTrack,
		ColumnTrackTotal, FieldDisc, ColumnDiscTotal, ColumnFormat,
	}
	Themes        = []string{ThemeSystem, ThemeLight, ThemeDark}
	LyricsFormats = []string{LyricsFormatLRC, LyricsFormatTTML, LyricsFormatBoth}
	LyricsExtras  = []string{LyricsExtraNone, LyricsExtraTranslation, LyricsExtraTransliteration, LyricsExtraBoth}
)

type Settings struct {
	UI         UISettings         `yaml:"ui"`
	AppleMusic AppleMusicSettings `yaml:"apple_music"`
	Lyrics     LyricsSettings     `yaml:"lyrics"`
	Write      WriteSettings      `yaml:"write"`
}

type UISettings struct {
	Theme       string          `yaml:"theme"`
	Language    string          `yaml:"language"`
	SkipConfirm bool            `yaml:"skip_confirm"`
	Columns     map[string]bool `yaml:"columns"`
}

type AppleMusicSettings struct {
	Region         string `yaml:"region"`
	Locale         string `yaml:"locale"`
	MediaUserToken string `yaml:"media_user_token"`
}

type LyricsSettings struct {
	Download bool   `yaml:"download"`
	Format   string `yaml:"format"`
	Syllable bool   `yaml:"syllable"`
	Locale   string `yaml:"locale"`
	Extra    string `yaml:"extra"`
	Replace  bool   `yaml:"replace"`
}

type WriteSettings struct {
	Rename         bool            `yaml:"rename"`
	Template       string          `yaml:"template"`
	Clear          bool            `yaml:"clear"`
	MatchByTrack   bool            `yaml:"match_by_track"`
	M4ASingleValue bool            `yaml:"m4a_single_value"`
	Fields         map[string]bool `yaml:"fields"`
}

func ResolveLyricsLocale(lyricsLocale, locale string) string {
	return cmp.Or(strings.TrimSpace(lyricsLocale), strings.TrimSpace(locale))
}

func (s Settings) EffectiveLyricsLocale() string {
	return ResolveLyricsLocale(s.Lyrics.Locale, s.AppleMusic.Locale)
}

func Defaults() Settings {
	s := Settings{
		UI: UISettings{
			Theme:    ThemeSystem,
			Language: LangEN,
			Columns:  map[string]bool{},
		},
		AppleMusic: AppleMusicSettings{
			Region: "sg",
			Locale: "zh-Hans-CN",
		},
		Lyrics: LyricsSettings{
			Format:   LyricsFormatLRC,
			Syllable: true,
			Extra:    LyricsExtraTranslation,
			Replace:  true,
		},
		Write: WriteSettings{
			Template: "{track:02d} - {title}",
			Fields:   map[string]bool{},
		},
	}
	for _, k := range Fields {
		s.Write.Fields[k] = true
	}
	for _, k := range Columns {
		s.UI.Columns[k] = true
	}
	return s
}

func Load(path string) (Settings, error) {
	return LoadWithDefaults(path, Defaults())
}

func LoadWithDefaults(path string, defaults Settings) (Settings, error) {
	s := defaults
	b, err := os.ReadFile(path) //nolint:gosec // G304: path is the resolved local config file path
	if errors.Is(err, os.ErrNotExist) {
		return s, Save(path, s)
	}
	if err != nil {
		return s, err
	}
	// YAML type errors may quote the credential value.
	if yaml.Unmarshal(b, &s) != nil || s.Write.Fields == nil || s.UI.Columns == nil {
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
