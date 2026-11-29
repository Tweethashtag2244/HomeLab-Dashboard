package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	maxWallpaperUploadBytes = 25 << 20 // 25 MiB
	appearanceStartMarker   = "/*CV_APPEARANCE_START*/"
	appearanceEndMarker     = "/*CV_APPEARANCE_END*/"
	urlsStartMarker         = "/*CV_URLS_START*/"
	urlsEndMarker           = "/*CV_URLS_END*/"
)

var publicCustomJSMu sync.Mutex

// patchPublicCustomJSMarker atomically replaces content between startMarker and endMarker
// in public/custom.js while holding publicCustomJSMu so AppearanceManager and PublicCatalogManager
// never race on the same file.
func patchPublicCustomJSMarker(path, startMarker, endMarker, innerJS string) error {
	if path == "" {
		return nil
	}
	publicCustomJSMu.Lock()
	defer publicCustomJSMu.Unlock()

	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	text := string(raw)
	sIdx := strings.Index(text, startMarker)
	eIdx := strings.Index(text, endMarker)
	if sIdx < 0 || eIdx < 0 || eIdx <= sIdx {
		return nil
	}
	replacement := startMarker + innerJS + endMarker
	updated := text[:sIdx] + replacement + text[eIdx+len(endMarker):]
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(updated), 0644); err != nil {
		return err
	}
	_ = os.Chown(tmp, 1000, 100)
	return os.Rename(tmp, path)
}

var validUploadName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,120}$`)

var allowedWallpaperExts = map[string]bool{
	".jpg":  true,
	".jpeg": true,
	".png":  true,
	".webp": true,
	".gif":  true,
	".avif": true,
	".mp4":  true,
	".webm": true,
}

type AdaptivePalette struct {
	IsDark      bool   `json:"is_dark"`
	Accent      string `json:"accent"`
	Accent2     string `json:"accent2"`
	Heading     string `json:"heading"`
	Text        string `json:"text"`
	Muted       string `json:"muted"`
	GlassTint   string `json:"glass_tint"`
	GlassBorder string `json:"glass_border"`
}

type SlotTheme struct {
	Kind            string          `json:"kind"` // live, gradient, color, image, video
	LivePreset      string          `json:"live_preset"`
	Motion          string          `json:"motion"` // smooth, calm, static
	Color           string          `json:"color"`
	GradC1          string          `json:"grad_c1"`
	GradC2          string          `json:"grad_c2"`
	GradC3          string          `json:"grad_c3"`
	GradAngle       int             `json:"grad_angle"`
	MediaURL        string          `json:"media_url"`
	BgBlur          int             `json:"bg_blur"`          // 0..24
	BgDim           int             `json:"bg_dim"`           // 0..75
	GlassOpacity    int             `json:"glass_opacity"`    // 6..60
	GlassBlur       int             `json:"glass_blur"`       // 4..24 (capped at 24px to prevent GPU compositor strobing)
	GlassSaturation int             `json:"glass_saturation"` // 100..160
	BorderOpacity   int             `json:"border_opacity"`   // 6..80
	CardRadius      int             `json:"card_radius"`      // 8..24
	FontFamily      string          `json:"font_family"`      // inter, space, jakarta, outfit, mono, system
	AutoTheme       *bool           `json:"auto_theme,omitempty"`
	Palette         AdaptivePalette `json:"palette"`
}

type AppearanceConfig struct {
	Version     int       `json:"version"`
	UpdatedAt   int64     `json:"updated_at"`
	AdminLayout string    `json:"admin_layout"` // top, left, right (never bottom)
	AdminDark   SlotTheme `json:"admin_dark"`
	AdminLight  SlotTheme `json:"admin_light"`
	PublicDark  SlotTheme `json:"public_dark"`
	PublicLight SlotTheme `json:"public_light"`
}

func boolPtr(v bool) *bool { return &v }

func defaultAppearanceConfig() AppearanceConfig {
	return AppearanceConfig{
		Version:     3,
		UpdatedAt:   time.Now().Unix(),
		AdminLayout: "top",
		AdminDark: SlotTheme{
			Kind:            "live",
			LivePreset:      "neon_mesh",
			Motion:          "smooth",
			Color:           "#080b16",
			GradC1:          "#17103a",
			GradC2:          "#0a1d36",
			GradC3:          "#250d2b",
			GradAngle:       135,
			BgBlur:          0,
			BgDim:           12,
			GlassOpacity:    26,
			GlassBlur:       18,
			GlassSaturation: 135,
			BorderOpacity:   18,
			CardRadius:      16,
			FontFamily:      "inter",
			AutoTheme:       boolPtr(true),
			Palette: AdaptivePalette{
				IsDark:      true,
				Accent:      "#8b6cff",
				Accent2:     "#2ee6c5",
				Heading:     "#f4f5ff",
				Text:        "#eceeff",
				Muted:       "#b2b6d4",
				GlassTint:   "14, 18, 34",
				GlassBorder: "255, 255, 255",
			},
		},
		AdminLight: SlotTheme{
			Kind:            "live",
			LivePreset:      "aurora",
			Motion:          "smooth",
			Color:           "#ece9f7",
			GradC1:          "#ffd6c2",
			GradC2:          "#cfc4ff",
			GradC3:          "#b3efe0",
			GradAngle:       135,
			BgBlur:          0,
			BgDim:           0,
			GlassOpacity:    28,
			GlassBlur:       18,
			GlassSaturation: 135,
			BorderOpacity:   50,
			CardRadius:      16,
			FontFamily:      "inter",
			AutoTheme:       boolPtr(true),
			Palette: AdaptivePalette{
				IsDark:      false,
				Accent:      "#6344f5",
				Accent2:     "#0a9d84",
				Heading:     "#141422",
				Text:        "#181928",
				Muted:       "#4c4f69",
				GlassTint:   "255, 255, 255",
				GlassBorder: "255, 255, 255",
			},
		},
		PublicDark: SlotTheme{
			Kind:            "live",
			LivePreset:      "starfield",
			Motion:          "smooth",
			Color:           "#070a14",
			GradC1:          "#130f33",
			GradC2:          "#0a2238",
			GradC3:          "#1d0f2e",
			GradAngle:       140,
			BgBlur:          0,
			BgDim:           10,
			GlassOpacity:    24,
			GlassBlur:       18,
			GlassSaturation: 135,
			BorderOpacity:   18,
			CardRadius:      16,
			FontFamily:      "inter",
			AutoTheme:       boolPtr(true),
			Palette: AdaptivePalette{
				IsDark:      true,
				Accent:      "#8b6cff",
				Accent2:     "#38e8cb",
				Heading:     "#f4f6ff",
				Text:        "#eceeff",
				Muted:       "#b5bad8",
				GlassTint:   "14, 18, 34",
				GlassBorder: "255, 255, 255",
			},
		},
		PublicLight: SlotTheme{
			Kind:            "live",
			LivePreset:      "aurora",
			Motion:          "smooth",
			Color:           "#f3effc",
			GradC1:          "#ffd1bd",
			GradC2:          "#d4c7ff",
			GradC3:          "#b6f0df",
			GradAngle:       135,
			BgBlur:          0,
			BgDim:           0,
			GlassOpacity:    28,
			GlassBlur:       18,
			GlassSaturation: 135,
			BorderOpacity:   52,
			CardRadius:      16,
			FontFamily:      "inter",
			AutoTheme:       boolPtr(true),
			Palette: AdaptivePalette{
				IsDark:      false,
				Accent:      "#6344f5",
				Accent2:     "#0a9d84",
				Heading:     "#141422",
				Text:        "#181928",
				Muted:       "#4e506b",
				GlassTint:   "255, 255, 255",
				GlassBorder: "255, 255, 255",
			},
		},
	}
}

type AppearanceManager struct {
	mu             sync.RWMutex
	path           string
	wallpapersDir  string
	publicCustomJS string
	cfg            AppearanceConfig
}

func NewAppearanceManager(path, wallpapersDir, publicCustomJS string) (*AppearanceManager, error) {
	am := &AppearanceManager{
		path:           path,
		wallpapersDir:  wallpapersDir,
		publicCustomJS: publicCustomJS,
		cfg:            defaultAppearanceConfig(),
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(wallpapersDir, 0755); err != nil {
		return nil, err
	}
	if data, err := os.ReadFile(path); err == nil {
		var parsed AppearanceConfig
		if json.Unmarshal(data, &parsed) == nil {
			am.cfg = sanitizeAppearance(parsed)
			// Persist sanitized v3 upgrades (e.g. capping old glass_blur=38 -> 24 to eliminate strobing)
			_ = am.saveLocked()
		}
	} else {
		_ = am.saveLocked()
	}
	_ = am.syncPublicCustomJSLocked()
	return am, nil
}

func sanitizeSlot(s, fallback SlotTheme) SlotTheme {
	switch s.Kind {
	case "live", "gradient", "color", "image", "video":
	default:
		s.Kind = fallback.Kind
	}
	if s.LivePreset == "" {
		s.LivePreset = fallback.LivePreset
	}
	switch s.Motion {
	case "smooth", "calm", "static":
	default:
		s.Motion = fallback.Motion
	}
	if s.Color == "" {
		s.Color = fallback.Color
	}
	if s.GradC1 == "" {
		s.GradC1 = fallback.GradC1
	}
	if s.GradC2 == "" {
		s.GradC2 = fallback.GradC2
	}
	if s.GradC3 == "" {
		s.GradC3 = fallback.GradC3
	}
	if s.GradAngle < 0 || s.GradAngle > 360 {
		s.GradAngle = fallback.GradAngle
	}
	if s.BgBlur < 0 {
		s.BgBlur = 0
	}
	if s.BgBlur > 24 {
		s.BgBlur = 24
	}
	if s.BgDim < 0 {
		s.BgDim = 0
	}
	if s.BgDim > 75 {
		s.BgDim = 75
	}
	if s.GlassOpacity < 6 || s.GlassOpacity > 60 {
		s.GlassOpacity = fallback.GlassOpacity
	}
	if s.GlassBlur < 4 {
		s.GlassBlur = fallback.GlassBlur
	}
	if s.GlassBlur > 24 {
		s.GlassBlur = 24
	}
	if s.GlassSaturation < 100 || s.GlassSaturation > 160 {
		s.GlassSaturation = fallback.GlassSaturation
	}
	if s.BorderOpacity < 6 || s.BorderOpacity > 80 {
		s.BorderOpacity = fallback.BorderOpacity
	}
	if s.CardRadius < 8 || s.CardRadius > 24 {
		s.CardRadius = fallback.CardRadius
	}
	switch s.FontFamily {
	case "inter", "space", "jakarta", "outfit", "mono", "system":
	default:
		s.FontFamily = fallback.FontFamily
	}
	if s.AutoTheme == nil {
		s.AutoTheme = boolPtr(true)
	}
	if s.Palette.Accent == "" {
		s.Palette = fallback.Palette
	}
	if s.Palette.Accent2 == "" {
		s.Palette.Accent2 = fallback.Palette.Accent2
	}
	if s.Palette.Heading == "" {
		s.Palette.Heading = fallback.Palette.Heading
	}
	if s.Palette.Text == "" {
		s.Palette.Text = fallback.Palette.Text
	}
	if s.Palette.Muted == "" {
		s.Palette.Muted = fallback.Palette.Muted
	}
	if s.Palette.GlassTint == "" {
		s.Palette.GlassTint = fallback.Palette.GlassTint
	}
	if s.Palette.GlassBorder == "" {
		s.Palette.GlassBorder = fallback.Palette.GlassBorder
	}
	return s
}

func sanitizeAppearance(in AppearanceConfig) AppearanceConfig {
	def := defaultAppearanceConfig()
	in.Version = 3
	if in.UpdatedAt <= 0 {
		in.UpdatedAt = time.Now().Unix()
	}
	switch in.AdminLayout {
	case "top", "left", "right":
	default:
		in.AdminLayout = "top"
	}
	in.AdminDark = sanitizeSlot(in.AdminDark, def.AdminDark)
	in.AdminLight = sanitizeSlot(in.AdminLight, def.AdminLight)
	in.PublicDark = sanitizeSlot(in.PublicDark, def.PublicDark)
	in.PublicLight = sanitizeSlot(in.PublicLight, def.PublicLight)
	return in
}

func (am *AppearanceManager) Get() AppearanceConfig {
	am.mu.RLock()
	defer am.mu.RUnlock()
	return am.cfg
}

func (am *AppearanceManager) Update(next AppearanceConfig) (AppearanceConfig, error) {
	am.mu.Lock()
	defer am.mu.Unlock()
	next.UpdatedAt = time.Now().Unix()
	am.cfg = sanitizeAppearance(next)
	if err := am.saveLocked(); err != nil {
		return am.cfg, err
	}
	_ = am.syncPublicCustomJSLocked()
	return am.cfg, nil
}

func (am *AppearanceManager) saveLocked() error {
	b, err := json.MarshalIndent(am.cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := am.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0644); err != nil {
		return err
	}
	return os.Rename(tmp, am.path)
}

func (am *AppearanceManager) syncPublicCustomJSLocked() error {
	if am.publicCustomJS == "" {
		return nil
	}
	pubPayload := map[string]any{
		"updated_at":   am.cfg.UpdatedAt,
		"public_dark":  am.cfg.PublicDark,
		"public_light": am.cfg.PublicLight,
	}
	jb, err := json.Marshal(pubPayload)
	if err != nil {
		return err
	}
	return patchPublicCustomJSMarker(
		am.publicCustomJS,
		appearanceStartMarker,
		appearanceEndMarker,
		"window.__cvPublicAppearance="+string(jb)+";",
	)
}

type UploadedWallpaper struct {
	Name string `json:"name"`
	URL  string `json:"url"`
	Size int64  `json:"size"`
	Kind string `json:"kind"` // image or video
}

func (am *AppearanceManager) ListUploads() ([]UploadedWallpaper, error) {
	entries, err := os.ReadDir(am.wallpapersDir)
	if err != nil {
		return nil, err
	}
	out := make([]UploadedWallpaper, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		ext := strings.ToLower(filepath.Ext(name))
		if !allowedWallpaperExts[ext] {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		kind := "image"
		if ext == ".mp4" || ext == ".webm" {
			kind = "video"
		}
		out = append(out, UploadedWallpaper{
			Name: name,
			URL:  "/ctrl/public/wallpapers/" + name,
			Size: info.Size(),
			Kind: kind,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name > out[j].Name })
	return out, nil
}

func (am *AppearanceManager) SaveUpload(r *http.Request) (UploadedWallpaper, error) {
	r.Body = http.MaxBytesReader(nil, r.Body, maxWallpaperUploadBytes+1024*64)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		return UploadedWallpaper{}, fmt.Errorf("upload parse error (max 25MB): %w", err)
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		return UploadedWallpaper{}, errors.New("missing file field")
	}
	defer file.Close()

	ext := strings.ToLower(filepath.Ext(hdr.Filename))
	if !allowedWallpaperExts[ext] {
		return UploadedWallpaper{}, errors.New("unsupported file type (use jpg, png, webp, gif, avif, mp4, or webm)")
	}
	rb := make([]byte, 8)
	_, _ = rand.Read(rb)
	fname := "wp-" + hex.EncodeToString(rb) + ext
	destPath := filepath.Join(am.wallpapersDir, fname)

	outFile, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	if err != nil {
		return UploadedWallpaper{}, err
	}
	n, copyErr := io.Copy(outFile, io.LimitReader(file, maxWallpaperUploadBytes+1))
	closeErr := outFile.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(destPath)
		return UploadedWallpaper{}, errors.New("failed writing uploaded wallpaper")
	}
	if n > maxWallpaperUploadBytes {
		_ = os.Remove(destPath)
		return UploadedWallpaper{}, errors.New("file exceeds 25 MB limit")
	}
	kind := "image"
	if ext == ".mp4" || ext == ".webm" {
		kind = "video"
	}
	return UploadedWallpaper{
		Name: fname,
		URL:  "/ctrl/public/wallpapers/" + fname,
		Size: n,
		Kind: kind,
	}, nil
}

func (am *AppearanceManager) DeleteUpload(name string) error {
	if !validUploadName.MatchString(name) {
		return errors.New("invalid filename")
	}
	return os.Remove(filepath.Join(am.wallpapersDir, name))
}

func (am *AppearanceManager) ServeWallpaper(w http.ResponseWriter, r *http.Request, name string) {
	if !validUploadName.MatchString(name) {
		http.NotFound(w, r)
		return
	}
	ext := strings.ToLower(filepath.Ext(name))
	if !allowedWallpaperExts[ext] {
		http.NotFound(w, r)
		return
	}
	full := filepath.Join(am.wallpapersDir, name)
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Cache-Control", "public, max-age=604800, immutable")
	http.ServeFile(w, r, full)
}
