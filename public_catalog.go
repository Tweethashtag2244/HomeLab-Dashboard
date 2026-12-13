package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
)

type PublicServicePreset struct {
	Name          string `json:"name"`
	PublicGroup   string `json:"public_group"`
	Icon          string `json:"icon"`
	LocalURL      string `json:"local_url"`
	RemoteURL     string `json:"remote_url"`
	Description   string `json:"description"`
	SiteMonitor   string `json:"site_monitor"`
	EnableMonitor bool   `json:"enable_monitor"`
}

type CatalogServiceItem struct {
	Name          string               `json:"name"`
	AdminGroup    string               `json:"admin_group"`
	HasInsights   bool                 `json:"has_insights"`
	OnPublic      bool                 `json:"on_public"`
	PublicGroup   string               `json:"public_group"`
	Preset        PublicServicePreset  `json:"preset"`
	HasCustom     bool                 `json:"has_custom"`
	CurrentPublic *PublicServicePreset `json:"current_public,omitempty"`
}

type DualURLPair struct {
	Name   string `json:"name,omitempty"`
	Public bool   `json:"public"`
	Local  string `json:"local"`
	Remote string `json:"remote"`
}

type CatalogResponse struct {
	Services     []CatalogServiceItem `json:"services"`
	PublicGroups []string             `json:"public_groups"`
	DualURLs     []DualURLPair        `json:"dual_urls"`
}

type urlsConfigFile struct {
	PublicHosts     map[string]string `json:"public_hosts,omitempty"`
	AdminHosts      map[string]string `json:"admin_hosts,omitempty"`
	DualURLServices []DualURLPair     `json:"dual_url_services"`
}

type savedPresetsFile struct {
	Version int                            `json:"version"`
	Presets map[string]PublicServicePreset `json:"presets"` // keyed by lowercase service name
}

type yamlServiceRecord struct {
	Name        string
	Icon        string
	Href        string
	Description string
	SiteMonitor string
	HasInsights bool // server, container, widget, widgets, showStats
}

type yamlGroupRecord struct {
	Name     string
	Services []yamlServiceRecord
}

type builtinPublicPreset struct {
	PublicGroup   string
	Description   string
	RemoteURL     string
	SiteMonitor   string
	EnableMonitor bool
}

// Default clean public presets for every known CasaVault service.
// Zero admin insights (no server, container, widget, showStats, CPU/MEM/RX/TX) are ever included.
var builtinPublicPresets = map[string]builtinPublicPreset{
	"jellyfin": {
		PublicGroup:   "Media & Reading",
		Description:   "Movies, Shows & Anime Streaming",
		RemoteURL:     "https://jellyfin.homelab.example.com",
		SiteMonitor:   "http://192.168.1.100:8097/health",
		EnableMonitor: true,
	},
	"jellyseerr": {
		PublicGroup:   "Media & Reading",
		Description:   "Request New Movies & Shows",
		RemoteURL:     "https://jellyseerr.homelab.example.com",
		SiteMonitor:   "http://192.168.1.100:5055/api/v1/status",
		EnableMonitor: true,
	},
	"kavita": {
		PublicGroup:   "Media & Reading",
		Description:   "Manga, Light Novels & Books",
		RemoteURL:     "https://kavita.homelab.example.com",
		SiteMonitor:   "http://192.168.1.100:5000",
		EnableMonitor: true,
	},
	"komga": {
		PublicGroup:   "Media & Reading",
		Description:   "Comics & Manga Reader",
		RemoteURL:     "https://komga.homelab.example.com",
		SiteMonitor:   "http://192.168.1.100:25600",
		EnableMonitor: true,
	},
	"komf": {
		PublicGroup:   "Media & Reading",
		Description:   "Manga Metadata Fetcher",
		SiteMonitor:   "http://192.168.1.100:8085",
		EnableMonitor: true,
	},
	"immich": {
		PublicGroup:   "Photos, Files & Search",
		Description:   "Photos & Video Gallery",
		RemoteURL:     "https://immich.homelab.example.com",
		SiteMonitor:   "http://192.168.1.100:2283/api/server/ping",
		EnableMonitor: true,
	},
	"photoprism": {
		PublicGroup:   "Photos, Files & Search",
		Description:   "Photo Archive & Gallery",
		RemoteURL:     "https://photoprism.homelab.example.com",
		SiteMonitor:   "http://192.168.1.100:2342",
		EnableMonitor: true,
	},
	"searxng": {
		PublicGroup:   "Photos, Files & Search",
		Description:   "Private Meta-Search Engine",
		RemoteURL:     "https://searxng.homelab.example.com",
		SiteMonitor:   "http://192.168.1.100:9988",
		EnableMonitor: true,
	},
	"webdav": {
		PublicGroup:   "Photos, Files & Search",
		Description:   "File Sync & Remote Shares",
		RemoteURL:     "https://webdav.homelab.example.com",
		SiteMonitor:   "",
		EnableMonitor: false, // WebDAV returns HTTP 401 without auth
	},
	"qbittorrent": {
		PublicGroup:   "Downloads & Arr Stack",
		Description:   "Torrent Client",
		SiteMonitor:   "http://192.168.1.100:8701",
		EnableMonitor: true,
	},
	"gluetun vpn": {
		PublicGroup:   "Downloads & Arr Stack",
		Description:   "VPN Tunnel",
		EnableMonitor: false,
	},
	"sonarr": {
		PublicGroup:   "Downloads & Arr Stack",
		Description:   "TV & Anime Library",
		SiteMonitor:   "http://192.168.1.100:8989",
		EnableMonitor: true,
	},
	"radarr": {
		PublicGroup:   "Downloads & Arr Stack",
		Description:   "Movie Library",
		SiteMonitor:   "http://192.168.1.100:7878",
		EnableMonitor: true,
	},
	"lidarr": {
		PublicGroup:   "Downloads & Arr Stack",
		Description:   "Music Library",
		SiteMonitor:   "http://192.168.1.100:8686",
		EnableMonitor: true,
	},
	"prowlarr": {
		PublicGroup:   "Downloads & Arr Stack",
		Description:   "Indexer Manager",
		SiteMonitor:   "http://192.168.1.100:9696",
		EnableMonitor: true,
	},
	"bazarr": {
		PublicGroup:   "Downloads & Arr Stack",
		Description:   "Subtitle Manager",
		SiteMonitor:   "http://192.168.1.100:6767",
		EnableMonitor: true,
	},
	"flaresolverr": {
		PublicGroup:   "Downloads & Arr Stack",
		Description:   "Anti-Bot Proxy",
		SiteMonitor:   "http://192.168.1.100:8191",
		EnableMonitor: true,
	},
	"openmediavault": {
		PublicGroup:   "Host, Cloud & Network",
		Description:   "NAS Management",
		SiteMonitor:   "http://192.168.1.100:8080",
		EnableMonitor: true,
	},
	"casaos": {
		PublicGroup:   "Host, Cloud & Network",
		Description:   "CasaOS Web UI",
		SiteMonitor:   "http://192.168.1.100",
		EnableMonitor: true,
	},
	"portainer": {
		PublicGroup:   "Host, Cloud & Network",
		Description:   "Docker Stack Manager",
		SiteMonitor:   "http://192.168.1.100:9000",
		EnableMonitor: true,
	},
	"nginx proxy manager": {
		PublicGroup:   "Host, Cloud & Network",
		Description:   "Reverse Proxy Gateway",
		RemoteURL:     "https://homelab.example.com",
		SiteMonitor:   "https://homelab.example.com",
		EnableMonitor: true,
	},
	"uptime kuma": {
		PublicGroup:   "Host, Cloud & Network",
		Description:   "Service Status Monitor",
		RemoteURL:     "https://status.homelab.example.com",
		SiteMonitor:   "https://status.homelab.example.com",
		EnableMonitor: true,
	},
	"proxmox ve": {
		PublicGroup:   "Host, Cloud & Network",
		Description:   "Proxmox Virtualization",
		RemoteURL:     "https://proxmox.homelab.example.com",
		EnableMonitor: false,
	},
	"raspberry pi 400": {
		PublicGroup:   "Host, Cloud & Network",
		Description:   "Tailscale Subnet Router",
		EnableMonitor: false,
	},
	"tp-link archer c6 ap": {
		PublicGroup:   "Host, Cloud & Network",
		Description:   "Local Wi-Fi Access Point",
		SiteMonitor:   "http://192.168.1.244",
		EnableMonitor: true,
	},
	"openwrt jcow414 router": {
		PublicGroup:   "Host, Cloud & Network",
		Description:   "Primary LAN Router",
		EnableMonitor: false,
	},
	"jio fiber gateway": {
		PublicGroup:   "Host, Cloud & Network",
		Description:   "ISP Gateway",
		EnableMonitor: false,
	},
	"stirling pdf": {
		PublicGroup:   "Utilities (On-Demand)",
		Description:   "Merge, Split & Convert PDFs",
		RemoteURL:     "https://pdfutils.homelab.example.com",
		SiteMonitor:   "http://192.168.1.100:32771",
		EnableMonitor: true,
	},
	"librespeed": {
		PublicGroup:   "Utilities (On-Demand)",
		Description:   "Local & VPN Speed Test",
		RemoteURL:     "https://speedtest.homelab.example.com",
		SiteMonitor:   "http://192.168.1.100:32773",
		EnableMonitor: true,
	},
	"remote chrome": {
		PublicGroup:   "Utilities (On-Demand)",
		Description:   "Isolated Remote Browser",
		RemoteURL:     "https://browser.homelab.example.com",
		SiteMonitor:   "https://192.168.1.100:3001",
		EnableMonitor: true,
	},
	"convertx": {
		PublicGroup:   "Utilities (On-Demand)",
		Description:   "Universal File Converter",
		SiteMonitor:   "http://192.168.1.100:3333",
		EnableMonitor: true,
	},
	"it-tools": {
		PublicGroup:   "Utilities (On-Demand)",
		Description:   "Developer Utilities",
		SiteMonitor:   "http://192.168.1.100:32770",
		EnableMonitor: true,
	},
	"nextcloud": {
		PublicGroup:   "Photos, Files & Search",
		Description:   "Self-Hosted Cloud Drive",
		SiteMonitor:   "http://192.168.1.100:10081",
		EnableMonitor: true,
	},
}

type PublicCatalogManager struct {
	mu                 sync.RWMutex
	presetsPath        string
	adminServicesPath  string
	publicServicesPath string
	publicSettingsPath string
	urlsJSONPath       string
	publicCustomJSPath string
	presets            map[string]PublicServicePreset
}

func NewPublicCatalogManager(presetsPath, adminServicesPath, publicServicesPath, publicSettingsPath, urlsJSONPath, publicCustomJSPath string) (*PublicCatalogManager, error) {
	m := &PublicCatalogManager{
		presetsPath:        presetsPath,
		adminServicesPath:  adminServicesPath,
		publicServicesPath: publicServicesPath,
		publicSettingsPath: publicSettingsPath,
		urlsJSONPath:       urlsJSONPath,
		publicCustomJSPath: publicCustomJSPath,
		presets:            map[string]PublicServicePreset{},
	}
	if presetsPath != "" {
		if err := os.MkdirAll(filepath.Dir(presetsPath), 0755); err != nil {
			return nil, err
		}
		if raw, err := os.ReadFile(presetsPath); err == nil {
			var pf savedPresetsFile
			if json.Unmarshal(raw, &pf) == nil && pf.Presets != nil {
				for k, v := range pf.Presets {
					m.presets[strings.ToLower(strings.TrimSpace(k))] = v
				}
			}
		}
	}
	_ = m.syncPublicCustomJSLocked()
	return m, nil
}

func (m *PublicCatalogManager) GetCatalog() (CatalogResponse, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.buildCatalogLocked()
}

func (m *PublicCatalogManager) GetPublicDualURLs() []DualURLPair {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.collectDualURLsLocked(true)
}

// Publish adds or updates a service on the Public Homepage dashboard using ONLY
// safe public fields (icon, href, description, optional siteMonitor).
// Admin insights (server, container, widget, showStats, CPU/MEM/RX/TX) are NEVER carried over.
func (m *PublicCatalogManager) Publish(in PublicServicePreset, usePresetIfEmpty bool) (CatalogResponse, PublicServicePreset, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	name := strings.TrimSpace(in.Name)
	if name == "" {
		return CatalogResponse{}, PublicServicePreset{}, errors.New("service name is required")
	}

	var resolved PublicServicePreset
	if usePresetIfEmpty {
		cat, err := m.buildCatalogLocked()
		if err == nil {
			for _, item := range cat.Services {
				if strings.EqualFold(item.Name, name) {
					resolved = item.Preset
					name = item.Name // preserve canonical casing
					break
				}
			}
		}
	}

	merged := mergePreset(resolved, in)
	merged.Name = name
	clean, err := sanitizePublicPreset(merged)
	if err != nil {
		return CatalogResponse{}, PublicServicePreset{}, err
	}

	// Read current public/services.yaml
	groups, err := parseServicesYAML(m.publicServicesPath)
	if err != nil && !os.IsNotExist(err) {
		return CatalogResponse{}, PublicServicePreset{}, fmt.Errorf("read public services.yaml: %w", err)
	}

	// Build strict zero-insight public entry
	href := clean.LocalURL
	if href == "" {
		href = clean.RemoteURL
	}
	siteMon := ""
	if clean.EnableMonitor && clean.SiteMonitor != "" {
		siteMon = clean.SiteMonitor
	}
	newRec := yamlServiceRecord{
		Name:        clean.Name,
		Icon:        clean.Icon,
		Href:        href,
		Description: clean.Description,
		SiteMonitor: siteMon,
	}

	groups = upsertServiceInGroups(groups, clean.PublicGroup, newRec)
	if err := writePublicServicesYAML(m.publicServicesPath, groups); err != nil {
		return CatalogResponse{}, PublicServicePreset{}, fmt.Errorf("write public services.yaml: %w", err)
	}

	if err := syncPublicSettingsLayout(m.publicSettingsPath, groups); err != nil {
		return CatalogResponse{}, PublicServicePreset{}, fmt.Errorf("update public settings.yaml: %w", err)
	}

	// Remember this preset for future 1-click toggles
	m.presets[strings.ToLower(clean.Name)] = clean
	if err := m.savePresetsLocked(); err != nil {
		return CatalogResponse{}, PublicServicePreset{}, fmt.Errorf("save public presets: %w", err)
	}

	_ = m.updateURLsJSONLocked(clean.Name, true, clean.LocalURL, clean.RemoteURL)
	_ = m.syncPublicCustomJSLocked()

	cat, err := m.buildCatalogLocked()
	return cat, clean, err
}

// SavePreset stores a service's Public Preset without adding it to Public
// (unless alsoUpdatePublic is true AND the service is already live on Public).
func (m *PublicCatalogManager) SavePreset(in PublicServicePreset, alsoUpdateIfLive bool) (CatalogResponse, PublicServicePreset, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	clean, err := sanitizePublicPreset(in)
	if err != nil {
		return CatalogResponse{}, PublicServicePreset{}, err
	}

	// Preserve canonical admin casing if it exists
	if adminGroups, err := parseServicesYAML(m.adminServicesPath); err == nil {
		for _, g := range adminGroups {
			for _, s := range g.Services {
				if strings.EqualFold(s.Name, clean.Name) {
					clean.Name = s.Name
					break
				}
			}
		}
	}

	m.presets[strings.ToLower(clean.Name)] = clean
	if err := m.savePresetsLocked(); err != nil {
		return CatalogResponse{}, PublicServicePreset{}, fmt.Errorf("save public presets: %w", err)
	}

	// Check if already live on public
	onPublic := false
	if alsoUpdateIfLive {
		groups, err := parseServicesYAML(m.publicServicesPath)
		if err == nil {
			for _, g := range groups {
				for _, s := range g.Services {
					if strings.EqualFold(s.Name, clean.Name) {
						onPublic = true
						break
					}
				}
			}
			if onPublic {
				href := clean.LocalURL
				if href == "" {
					href = clean.RemoteURL
				}
				siteMon := ""
				if clean.EnableMonitor && clean.SiteMonitor != "" {
					siteMon = clean.SiteMonitor
				}
				groups = upsertServiceInGroups(groups, clean.PublicGroup, yamlServiceRecord{
					Name:        clean.Name,
					Icon:        clean.Icon,
					Href:        href,
					Description: clean.Description,
					SiteMonitor: siteMon,
				})
				if err := writePublicServicesYAML(m.publicServicesPath, groups); err != nil {
					return CatalogResponse{}, PublicServicePreset{}, err
				}
				if err := syncPublicSettingsLayout(m.publicSettingsPath, groups); err != nil {
					return CatalogResponse{}, PublicServicePreset{}, err
				}
			}
		}
	}

	_ = m.updateURLsJSONLocked(clean.Name, onPublic, clean.LocalURL, clean.RemoteURL)
	_ = m.syncPublicCustomJSLocked()

	cat, err := m.buildCatalogLocked()
	return cat, clean, err
}

// Remove deletes a service from public/services.yaml (and cleans empty groups from
// both public/services.yaml and public/settings.yaml) while retaining its saved preset.
func (m *PublicCatalogManager) Remove(name string) (CatalogResponse, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	name = strings.TrimSpace(name)
	if name == "" {
		return CatalogResponse{}, false, errors.New("service name is required")
	}

	groups, err := parseServicesYAML(m.publicServicesPath)
	if err != nil {
		return CatalogResponse{}, false, fmt.Errorf("read public services.yaml: %w", err)
	}

	nextGroups, removed, canonicalName := removeServiceFromGroups(groups, name)
	if !removed {
		cat, _ := m.buildCatalogLocked()
		return cat, false, nil
	}

	if err := writePublicServicesYAML(m.publicServicesPath, nextGroups); err != nil {
		return CatalogResponse{}, false, fmt.Errorf("write public services.yaml: %w", err)
	}
	if err := syncPublicSettingsLayout(m.publicSettingsPath, nextGroups); err != nil {
		return CatalogResponse{}, false, fmt.Errorf("update public settings.yaml: %w", err)
	}

	_ = m.updateURLsJSONLocked(canonicalName, false, "", "")
	_ = m.syncPublicCustomJSLocked()

	cat, err := m.buildCatalogLocked()
	return cat, true, err
}

func (m *PublicCatalogManager) buildCatalogLocked() (CatalogResponse, error) {
	adminGroups, err := parseServicesYAML(m.adminServicesPath)
	if err != nil && !os.IsNotExist(err) {
		return CatalogResponse{}, fmt.Errorf("read admin services.yaml: %w", err)
	}
	pubGroups, err := parseServicesYAML(m.publicServicesPath)
	if err != nil && !os.IsNotExist(err) {
		return CatalogResponse{}, fmt.Errorf("read public services.yaml: %w", err)
	}
	urlsCfg := readURLsJSON(m.urlsJSONPath)

	urlByName := map[string]DualURLPair{}
	urlByLocal := map[string]DualURLPair{}
	for _, d := range urlsCfg.DualURLServices {
		if d.Name != "" {
			urlByName[strings.ToLower(strings.TrimSpace(d.Name))] = d
		}
		if d.Local != "" {
			urlByLocal[normalizeURLKey(d.Local)] = d
		}
	}

	type pubLoc struct {
		group string
		rec   yamlServiceRecord
	}
	pubIndex := map[string]pubLoc{}
	pubGroupNames := make([]string, 0, len(pubGroups))
	seenPubGroups := map[string]bool{}
	for _, g := range pubGroups {
		if !seenPubGroups[strings.ToLower(g.Name)] {
			seenPubGroups[strings.ToLower(g.Name)] = true
			pubGroupNames = append(pubGroupNames, g.Name)
		}
		for _, s := range g.Services {
			pubIndex[strings.ToLower(s.Name)] = pubLoc{group: g.Name, rec: s}
		}
	}

	items := make([]CatalogServiceItem, 0, 40)
	seenNames := map[string]bool{}

	for _, ag := range adminGroups {
		for _, as := range ag.Services {
			key := strings.ToLower(as.Name)
			seenNames[key] = true

			preset := m.resolveDefaultPreset(as, ag.Name, urlByName, urlByLocal)
			hasCustom := false
			if saved, ok := m.presets[key]; ok {
				hasCustom = true
				preset = mergePreset(preset, saved)
				preset.Name = as.Name
			}

			item := CatalogServiceItem{
				Name:        as.Name,
				AdminGroup:  ag.Name,
				HasInsights: as.HasInsights,
				Preset:      preset,
				HasCustom:   hasCustom,
				PublicGroup: preset.PublicGroup,
			}

			if live, ok := pubIndex[key]; ok {
				item.OnPublic = true
				item.PublicGroup = live.group
				remoteURL := preset.RemoteURL
				if d, ok2 := urlByName[key]; ok2 && d.Remote != "" && !hasCustom {
					remoteURL = d.Remote
				}
				cur := PublicServicePreset{
					Name:          live.rec.Name,
					PublicGroup:   live.group,
					Icon:          live.rec.Icon,
					LocalURL:      live.rec.Href,
					RemoteURL:     remoteURL,
					Description:   live.rec.Description,
					SiteMonitor:   live.rec.SiteMonitor,
					EnableMonitor: live.rec.SiteMonitor != "",
				}
				item.CurrentPublic = &cur
				// Keep Preset aligned with live values unless user explicitly changed preset separately
				if !hasCustom {
					item.Preset = cur
				}
			}

			items = append(items, item)
		}
	}

	// Include any manually added public-only services not in admin/services.yaml
	for _, pg := range pubGroups {
		for _, ps := range pg.Services {
			key := strings.ToLower(ps.Name)
			if seenNames[key] {
				continue
			}
			remoteURL := ""
			if d, ok := urlByName[key]; ok {
				remoteURL = d.Remote
			} else if d, ok := urlByLocal[normalizeURLKey(ps.Href)]; ok {
				remoteURL = d.Remote
			}
			cur := PublicServicePreset{
				Name:          ps.Name,
				PublicGroup:   pg.Name,
				Icon:          ps.Icon,
				LocalURL:      ps.Href,
				RemoteURL:     remoteURL,
				Description:   ps.Description,
				SiteMonitor:   ps.SiteMonitor,
				EnableMonitor: ps.SiteMonitor != "",
			}
			if saved, ok := m.presets[key]; ok && saved.RemoteURL != "" {
				cur.RemoteURL = saved.RemoteURL
			}
			items = append(items, CatalogServiceItem{
				Name:          ps.Name,
				AdminGroup:    "",
				HasInsights:   false,
				OnPublic:      true,
				PublicGroup:   pg.Name,
				Preset:        cur,
				CurrentPublic: &cur,
			})
		}
	}

	return CatalogResponse{
		Services:     items,
		PublicGroups: pubGroupNames,
		DualURLs:     m.collectDualURLsLocked(false),
	}, nil
}

func (m *PublicCatalogManager) resolveDefaultPreset(as yamlServiceRecord, adminGroup string, urlByName, urlByLocal map[string]DualURLPair) PublicServicePreset {
	key := strings.ToLower(as.Name)
	pubGroup := mapAdminGroupToPublic(adminGroup)
	siteMon := as.SiteMonitor
	if siteMon == "" {
		siteMon = as.Href
	}
	p := PublicServicePreset{
		Name:          as.Name,
		PublicGroup:   pubGroup,
		Icon:          as.Icon,
		LocalURL:      as.Href,
		RemoteURL:     "",
		Description:   as.Description,
		SiteMonitor:   siteMon,
		EnableMonitor: isHTTPURL(siteMon),
	}
	if strings.Contains(strings.ToLower(as.Href), ".homelab.example.com") {
		p.RemoteURL = as.Href
	}

	if bi, ok := builtinPublicPresets[key]; ok {
		if bi.PublicGroup != "" {
			p.PublicGroup = bi.PublicGroup
		}
		if bi.Description != "" {
			p.Description = bi.Description
		}
		if bi.RemoteURL != "" {
			p.RemoteURL = bi.RemoteURL
		}
		p.SiteMonitor = bi.SiteMonitor
		p.EnableMonitor = bi.EnableMonitor
	}

	if d, ok := urlByName[key]; ok {
		if d.Local != "" && p.LocalURL == "" {
			p.LocalURL = d.Local
		}
		if d.Remote != "" {
			p.RemoteURL = d.Remote
		}
	} else if d, ok := urlByLocal[normalizeURLKey(as.Href)]; ok {
		if d.Remote != "" {
			p.RemoteURL = d.Remote
		}
	}
	return p
}

func mapAdminGroupToPublic(adminGroup string) string {
	switch strings.TrimSpace(adminGroup) {
	case "On-Demand Utilities":
		return "Utilities (On-Demand)"
	case "":
		return "Services"
	default:
		return strings.TrimSpace(adminGroup)
	}
}

func mergePreset(base, over PublicServicePreset) PublicServicePreset {
	out := base
	if strings.TrimSpace(over.Name) != "" {
		out.Name = strings.TrimSpace(over.Name)
	}
	if strings.TrimSpace(over.PublicGroup) != "" {
		out.PublicGroup = strings.TrimSpace(over.PublicGroup)
	}
	if strings.TrimSpace(over.Icon) != "" {
		out.Icon = strings.TrimSpace(over.Icon)
	}
	if strings.TrimSpace(over.LocalURL) != "" {
		out.LocalURL = strings.TrimSpace(over.LocalURL)
	}
	// RemoteURL, Description, SiteMonitor, EnableMonitor: only override from `over` when caller actually sent fields
	// (when usePresetIfEmpty is true and caller sent ONLY Name, preserve base values!).
	if over.LocalURL != "" || over.RemoteURL != "" || over.PublicGroup != "" || over.Description != "" || over.Icon != "" || over.SiteMonitor != "" {
		out.RemoteURL = strings.TrimSpace(over.RemoteURL)
		out.Description = strings.TrimSpace(over.Description)
		out.SiteMonitor = strings.TrimSpace(over.SiteMonitor)
		out.EnableMonitor = over.EnableMonitor
	}
	return out
}

func sanitizePublicPreset(in PublicServicePreset) (PublicServicePreset, error) {
	in.Name = trimLimit(in.Name, 80)
	in.PublicGroup = trimLimit(in.PublicGroup, 80)
	in.Icon = trimLimit(in.Icon, 180)
	in.LocalURL = trimLimit(in.LocalURL, 500)
	in.RemoteURL = trimLimit(in.RemoteURL, 500)
	in.Description = trimLimit(in.Description, 180)
	in.SiteMonitor = trimLimit(in.SiteMonitor, 500)

	if in.Name == "" {
		return in, errors.New("service name is required")
	}
	if in.PublicGroup == "" {
		in.PublicGroup = "Services"
	}
	if in.LocalURL == "" && in.RemoteURL == "" {
		return in, errors.New("at least one URL (Local or Remote HTTPS) is required")
	}
	if in.LocalURL != "" && !isHTTPURL(in.LocalURL) {
		return in, errors.New("local URL must start with http:// or https://")
	}
	if in.RemoteURL != "" && !isHTTPURL(in.RemoteURL) {
		return in, errors.New("remote URL must start with http:// or https://")
	}
	if in.EnableMonitor {
		if in.SiteMonitor == "" {
			if in.LocalURL != "" {
				in.SiteMonitor = in.LocalURL
			} else {
				in.SiteMonitor = in.RemoteURL
			}
		}
		if !isHTTPURL(in.SiteMonitor) {
			return in, errors.New("status monitor URL must start with http:// or https://")
		}
	} else {
		in.SiteMonitor = ""
	}
	return in, nil
}

func trimLimit(s string, max int) string {
	s = strings.TrimSpace(s)
	if len(s) > max {
		return s[:max]
	}
	return s
}

func isHTTPURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	return (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

func normalizeURLKey(raw string) string {
	return strings.TrimRight(strings.ToLower(strings.TrimSpace(raw)), "/")
}

func (m *PublicCatalogManager) savePresetsLocked() error {
	if m.presetsPath == "" {
		return nil
	}
	pf := savedPresetsFile{
		Version: 1,
		Presets: m.presets,
	}
	b, err := json.MarshalIndent(pf, "", "  ")
	if err != nil {
		return err
	}
	tmp := m.presetsPath + ".tmp"
	if err := os.WriteFile(tmp, b, 0644); err != nil {
		return err
	}
	return os.Rename(tmp, m.presetsPath)
}

func (m *PublicCatalogManager) collectDualURLsLocked(onlyPublic bool) []DualURLPair {
	urlsCfg := readURLsJSON(m.urlsJSONPath)
	pubNames := map[string]bool{}
	pubLocals := map[string]bool{}
	if onlyPublic {
		if pubGroups, err := parseServicesYAML(m.publicServicesPath); err == nil {
			for _, g := range pubGroups {
				for _, s := range g.Services {
					pubNames[strings.ToLower(strings.TrimSpace(s.Name))] = true
					if s.Href != "" {
						pubLocals[normalizeURLKey(s.Href)] = true
					}
				}
			}
		}
	}

	out := make([]DualURLPair, 0, len(urlsCfg.DualURLServices)+len(m.presets))
	idxByLocal := map[string]int{}

	addOrUpdate := func(p DualURLPair) {
		if p.Local == "" || p.Remote == "" {
			return
		}
		if normalizeURLKey(p.Local) == normalizeURLKey(p.Remote) {
			return
		}
		if onlyPublic {
			nameMatch := p.Name != "" && pubNames[strings.ToLower(strings.TrimSpace(p.Name))]
			localMatch := pubLocals[normalizeURLKey(p.Local)]
			if !nameMatch && !localMatch {
				return
			}
			p.Public = true
		}
		k := normalizeURLKey(p.Local)
		if idx, exists := idxByLocal[k]; exists {
			out[idx].Remote = p.Remote
			if p.Name != "" {
				out[idx].Name = p.Name
			}
			if p.Public {
				out[idx].Public = true
			}
			return
		}
		idxByLocal[k] = len(out)
		out = append(out, p)
	}

	for _, d := range urlsCfg.DualURLServices {
		addOrUpdate(d)
	}
	for _, p := range m.presets {
		addOrUpdate(DualURLPair{
			Name:   p.Name,
			Local:  p.LocalURL,
			Remote: p.RemoteURL,
		})
	}
	return out
}

func (m *PublicCatalogManager) writeURLsJSONLocked(cfg urlsConfigFile) error {
	if m.urlsJSONPath == "" {
		return nil
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := m.urlsJSONPath + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0644); err != nil {
		return err
	}
	_ = os.Chown(tmp, 1000, 100)
	return os.Rename(tmp, m.urlsJSONPath)
}

func (m *PublicCatalogManager) updateURLsJSONLocked(name string, onPublic bool, localURL, remoteURL string) error {
	if m.urlsJSONPath == "" {
		return nil
	}
	cfg := readURLsJSON(m.urlsJSONPath)
	found := false
	for i := range cfg.DualURLServices {
		if strings.EqualFold(cfg.DualURLServices[i].Name, name) {
			found = true
			cfg.DualURLServices[i].Public = onPublic
			if localURL != "" {
				cfg.DualURLServices[i].Local = localURL
			}
			if remoteURL != "" {
				cfg.DualURLServices[i].Remote = remoteURL
			}
			break
		}
	}
	if !found && localURL != "" && remoteURL != "" && normalizeURLKey(localURL) != normalizeURLKey(remoteURL) {
		cfg.DualURLServices = append(cfg.DualURLServices, DualURLPair{
			Name:   name,
			Public: onPublic,
			Local:  localURL,
			Remote: remoteURL,
		})
	}
	return m.writeURLsJSONLocked(cfg)
}

// SyncAdminServiceURL upserts or clears the dual LAN <-> Remote HTTPS pair for an Admin service in urls.json
// and syncs Public custom.js if needed.
func (m *PublicCatalogManager) SyncAdminServiceURL(origName, newName, localURL, remoteURL string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.urlsJSONPath == "" {
		return nil
	}
	cfg := readURLsJSON(m.urlsJSONPath)
	origName = strings.TrimSpace(origName)
	newName = strings.TrimSpace(newName)
	localURL = strings.TrimSpace(localURL)
	remoteURL = strings.TrimSpace(remoteURL)

	hasValidPair := localURL != "" && remoteURL != "" && normalizeURLKey(localURL) != normalizeURLKey(remoteURL)

	onPublic := false
	if pubGroups, err := parseServicesYAML(m.publicServicesPath); err == nil {
		for _, g := range pubGroups {
			for _, s := range g.Services {
				if (newName != "" && strings.EqualFold(s.Name, newName)) || (origName != "" && strings.EqualFold(s.Name, origName)) {
					onPublic = true
					break
				}
			}
		}
	}

	next := make([]DualURLPair, 0, len(cfg.DualURLServices)+1)
	found := false
	for _, item := range cfg.DualURLServices {
		matches := (newName != "" && strings.EqualFold(item.Name, newName)) || (origName != "" && strings.EqualFold(item.Name, origName))
		if !matches {
			next = append(next, item)
			continue
		}
		if hasValidPair && !found {
			found = true
			pub := item.Public || onPublic
			next = append(next, DualURLPair{
				Name:   newName,
				Public: pub,
				Local:  localURL,
				Remote: remoteURL,
			})
		}
	}
	if hasValidPair && !found {
		next = append(next, DualURLPair{
			Name:   newName,
			Public: onPublic,
			Local:  localURL,
			Remote: remoteURL,
		})
	}
	cfg.DualURLServices = next

	if err := m.writeURLsJSONLocked(cfg); err != nil {
		return err
	}
	_ = m.syncPublicCustomJSLocked()
	return nil
}

// CleanupAdminServiceURL removes a deleted Admin service's urls.json pair unless it still exists on Public.
func (m *PublicCatalogManager) CleanupAdminServiceURL(name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	name = strings.TrimSpace(name)
	if name == "" || m.urlsJSONPath == "" {
		return nil
	}
	if pubGroups, err := parseServicesYAML(m.publicServicesPath); err == nil {
		for _, g := range pubGroups {
			for _, s := range g.Services {
				if strings.EqualFold(s.Name, name) {
					return nil
				}
			}
		}
	}
	cfg := readURLsJSON(m.urlsJSONPath)
	next := make([]DualURLPair, 0, len(cfg.DualURLServices))
	changed := false
	for _, item := range cfg.DualURLServices {
		if strings.EqualFold(item.Name, name) {
			changed = true
			continue
		}
		next = append(next, item)
	}
	if !changed {
		return nil
	}
	cfg.DualURLServices = next
	if err := m.writeURLsJSONLocked(cfg); err != nil {
		return err
	}
	_ = m.syncPublicCustomJSLocked()
	return nil
}

func (m *PublicCatalogManager) syncPublicCustomJSLocked() error {
	if m.publicCustomJSPath == "" {
		return nil
	}
	pairs := m.collectDualURLsLocked(true)
	slim := make([]map[string]string, 0, len(pairs))
	for _, p := range pairs {
		slim = append(slim, map[string]string{
			"local":  p.Local,
			"remote": p.Remote,
		})
	}
	jb, err := json.Marshal(slim)
	if err != nil {
		return err
	}
	return patchPublicCustomJSMarker(
		m.publicCustomJSPath,
		urlsStartMarker,
		urlsEndMarker,
		"window.__cvPublicUrls="+string(jb)+";",
	)
}

func readURLsJSON(path string) urlsConfigFile {
	var cfg urlsConfigFile
	if path == "" {
		return cfg
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return cfg
	}
	_ = json.Unmarshal(raw, &cfg)
	return cfg
}

// ===== YAML PARSING & STRICT ZERO-INSIGHT SERIALIZATION =====

func parseServicesYAML(path string) ([]yamlGroupRecord, error) {
	if path == "" {
		return nil, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.SequenceNode {
		return nil, nil
	}
	root := doc.Content[0]
	groups := make([]yamlGroupRecord, 0, len(root.Content))
	for _, gNode := range root.Content {
		if gNode.Kind != yaml.MappingNode || len(gNode.Content) < 2 {
			continue
		}
		gName := strings.TrimSpace(gNode.Content[0].Value)
		svcSeq := gNode.Content[1]
		grp := yamlGroupRecord{Name: gName}
		if svcSeq.Kind == yaml.SequenceNode {
			for _, sNode := range svcSeq.Content {
				if sNode.Kind != yaml.MappingNode || len(sNode.Content) < 2 {
					continue
				}
				sName := strings.TrimSpace(sNode.Content[0].Value)
				sFields := sNode.Content[1]
				rec := yamlServiceRecord{Name: sName}
				if sFields.Kind == yaml.MappingNode {
					for i := 0; i+1 < len(sFields.Content); i += 2 {
						k := strings.TrimSpace(sFields.Content[i].Value)
						v := sFields.Content[i+1]
						switch k {
						case "icon":
							rec.Icon = strings.TrimSpace(v.Value)
						case "href":
							rec.Href = strings.TrimSpace(v.Value)
						case "description":
							rec.Description = strings.TrimSpace(v.Value)
						case "siteMonitor":
							rec.SiteMonitor = strings.TrimSpace(v.Value)
						case "server", "container", "widget", "widgets", "showStats":
							rec.HasInsights = true
						}
					}
				}
				grp.Services = append(grp.Services, rec)
			}
		}
		groups = append(groups, grp)
	}
	return groups, nil
}

func upsertServiceInGroups(groups []yamlGroupRecord, targetGroup string, rec yamlServiceRecord) []yamlGroupRecord {
	targetGroup = strings.TrimSpace(targetGroup)
	// First check if service already exists in the exact target group (in-place update!)
	for gi := range groups {
		if strings.EqualFold(groups[gi].Name, targetGroup) {
			for si := range groups[gi].Services {
				if strings.EqualFold(groups[gi].Services[si].Name, rec.Name) {
					groups[gi].Services[si] = rec
					return groups
				}
			}
		}
	}

	// Otherwise remove from any other group first (cleaning up empty groups)
	cleaned, _, _ := removeServiceFromGroups(groups, rec.Name)

	// Append to existing target group if present
	for gi := range cleaned {
		if strings.EqualFold(cleaned[gi].Name, targetGroup) {
			cleaned[gi].Services = append(cleaned[gi].Services, rec)
			return cleaned
		}
	}

	// Create new group at the end
	cleaned = append(cleaned, yamlGroupRecord{
		Name:     targetGroup,
		Services: []yamlServiceRecord{rec},
	})
	return cleaned
}

func removeServiceFromGroups(groups []yamlGroupRecord, name string) ([]yamlGroupRecord, bool, string) {
	removed := false
	canonical := name
	out := make([]yamlGroupRecord, 0, len(groups))
	for _, g := range groups {
		kept := make([]yamlServiceRecord, 0, len(g.Services))
		for _, s := range g.Services {
			if strings.EqualFold(s.Name, name) {
				removed = true
				canonical = s.Name
				continue
			}
			kept = append(kept, s)
		}
		if len(kept) > 0 {
			out = append(out, yamlGroupRecord{Name: g.Name, Services: kept})
		}
	}
	return out, removed, canonical
}

func yamlScalar(v string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v}
}

func yamlIntScalar(v string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: v}
}

// writePublicServicesYAML serializes ONLY safe allowlisted public service fields
// (icon, href, description, optional siteMonitor). Admin insights are structurally impossible.
func writePublicServicesYAML(path string, groups []yamlGroupRecord) error {
	if path == "" {
		return nil
	}
	root := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	for _, g := range groups {
		if len(g.Services) == 0 {
			continue
		}
		svcSeq := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		for _, s := range g.Services {
			fields := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
			if s.Icon != "" {
				fields.Content = append(fields.Content, yamlScalar("icon"), yamlScalar(s.Icon))
			}
			fields.Content = append(fields.Content, yamlScalar("href"), yamlScalar(s.Href))
			if s.Description != "" {
				fields.Content = append(fields.Content, yamlScalar("description"), yamlScalar(s.Description))
			}
			if s.SiteMonitor != "" {
				fields.Content = append(fields.Content, yamlScalar("siteMonitor"), yamlScalar(s.SiteMonitor))
			}
			svcMap := &yaml.Node{
				Kind:    yaml.MappingNode,
				Tag:     "!!map",
				Content: []*yaml.Node{yamlScalar(s.Name), fields},
			}
			svcSeq.Content = append(svcSeq.Content, svcMap)
		}
		grpMap := &yaml.Node{
			Kind:    yaml.MappingNode,
			Tag:     "!!map",
			Content: []*yaml.Node{yamlScalar(g.Name), svcSeq},
		}
		root.Content = append(root.Content, grpMap)
	}

	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(root); err != nil {
		return err
	}
	if err := enc.Close(); err != nil {
		return err
	}

	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, buf.Bytes(), 0644); err != nil {
		return err
	}
	_ = os.Chown(tmp, 1000, 100)
	return os.Rename(tmp, path)
}

// syncPublicSettingsLayout ensures every active group in public/services.yaml has
// a clean `style: row` entry under `layout:` in public/settings.yaml and prunes
// removed empty groups while preserving all other settings verbatim.
func syncPublicSettingsLayout(path string, groups []yamlGroupRecord) error {
	if path == "" {
		return nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return err
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil
	}
	root := doc.Content[0]

	var layoutNode *yaml.Node
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == "layout" {
			layoutNode = root.Content[i+1]
			break
		}
	}
	if layoutNode == nil {
		layoutNode = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		root.Content = append(root.Content, yamlScalar("layout"), layoutNode)
	}

	activeSet := map[string]bool{}
	for _, g := range groups {
		if len(g.Services) > 0 {
			activeSet[strings.ToLower(g.Name)] = true
		}
	}

	// Preserve existing layout nodes for still-active groups
	existingByKey := map[string]*yaml.Node{}
	for i := 0; i+1 < len(layoutNode.Content); i += 2 {
		k := strings.ToLower(strings.TrimSpace(layoutNode.Content[i].Value))
		if activeSet[k] {
			existingByKey[k] = layoutNode.Content[i+1]
		}
	}

	// Rebuild layout mapping in group order
	newContent := make([]*yaml.Node, 0, len(groups)*2)
	for _, g := range groups {
		if len(g.Services) == 0 {
			continue
		}
		k := strings.ToLower(g.Name)
		valNode, ok := existingByKey[k]
		if !ok || valNode == nil {
			cols := "4"
			if strings.EqualFold(g.Name, "Utilities (On-Demand)") {
				cols = "3"
			}
			valNode = &yaml.Node{
				Kind: yaml.MappingNode,
				Tag:  "!!map",
				Content: []*yaml.Node{
					yamlScalar("style"), yamlScalar("row"),
					yamlScalar("columns"), yamlIntScalar(cols),
				},
			}
		}
		newContent = append(newContent, yamlScalar(g.Name), valNode)
	}
	layoutNode.Content = newContent

	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return err
	}
	if err := enc.Close(); err != nil {
		return err
	}

	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, buf.Bytes(), 0644); err != nil {
		return err
	}
	_ = os.Chown(tmp, 1000, 100)
	return os.Rename(tmp, path)
}
