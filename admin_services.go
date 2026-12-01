package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"gopkg.in/yaml.v3"
)

var (
	validPingHostRe  = regexp.MustCompile(`^[a-zA-Z0-9._:-]{1,128}$`)
	homepageVarRefRe = regexp.MustCompile(`\{\{(HOMEPAGE_VAR_[A-Z0-9_]+)\}\}`)
)

type AdminServiceItem struct {
	Name           string `json:"name"`
	Group          string `json:"group"`
	Icon           string `json:"icon"`
	Href           string `json:"href"`
	RemoteURL      string `json:"remote_url"`
	Description    string `json:"description"`
	MonitorKind    string `json:"monitor_kind"` // docker | siteMonitor | ping | none
	Server         string `json:"server,omitempty"`
	Container      string `json:"container,omitempty"`
	SiteMonitor    string `json:"site_monitor,omitempty"`
	Ping           string `json:"ping,omitempty"`
	HasWidget      bool   `json:"has_widget"`
	WidgetYAML     string `json:"widget_yaml,omitempty"`
	OnPublic       bool   `json:"on_public"`
	ContainerState string `json:"container_state,omitempty"`
}

type AdminGroupInfo struct {
	Name         string `json:"name"`
	Columns      int    `json:"columns"`
	ServiceCount int    `json:"service_count"`
}

type DiscoveredContainer struct {
	Name                 string `json:"name"`
	Image                string `json:"image"`
	State                string `json:"state"`
	Status               string `json:"status"`
	SuggestedName        string `json:"suggested_name"`
	SuggestedIcon        string `json:"suggested_icon"`
	SuggestedPort        int    `json:"suggested_port,omitempty"`
	SuggestedHref        string `json:"suggested_href,omitempty"`
	AlreadyOnDashboard   bool   `json:"already_on_dashboard"`
	DashboardServiceName string `json:"dashboard_service_name,omitempty"`
	PublicPorts          []int  `json:"public_ports,omitempty"`
}

type AdminServicesResponse struct {
	Services            []AdminServiceItem    `json:"services"`
	Groups              []AdminGroupInfo      `json:"groups"`
	Containers          []DiscoveredContainer `json:"containers"`
	DefaultHostIP       string                `json:"default_host_ip"`
	DefaultDockerServer string                `json:"default_docker_server"`
	DualURLs            []DualURLPair         `json:"dual_urls"`
}

type AdminServiceSaveReq struct {
	OriginalName string `json:"original_name,omitempty"`
	Name         string `json:"name"`
	Group        string `json:"group"`
	GroupColumns int    `json:"group_columns,omitempty"`
	Icon         string `json:"icon"`
	Href         string `json:"href"`
	RemoteURL    string `json:"remote_url,omitempty"`
	Description  string `json:"description"`
	MonitorKind  string `json:"monitor_kind"` // docker | siteMonitor | ping | none
	Server       string `json:"server,omitempty"`
	Container    string `json:"container,omitempty"`
	SiteMonitor  string `json:"site_monitor,omitempty"`
	Ping         string `json:"ping,omitempty"`
	WidgetYAML   string `json:"widget_yaml,omitempty"`
}

type AdminServiceSaveResp struct {
	OK             bool                  `json:"ok"`
	Message        string                `json:"message"`
	Service        AdminServiceItem      `json:"service"`
	MissingEnvVars []string              `json:"missing_env_vars,omitempty"`
	State          AdminServicesResponse `json:"state"`
}

type AdminServiceManager struct {
	mu                sync.Mutex
	adminServicesPath string
	adminSettingsPath string
	adminEnvPath      string
	urlsJSONPath      string
	backupDir         string
	docker            *DockerClient
	pubCatalog        *PublicCatalogManager
	hostIP            string
	dockerServer      string
}

func NewAdminServiceManager(adminServicesPath, adminSettingsPath, adminEnvPath, urlsJSONPath, backupDir string, docker *DockerClient, pubCatalog *PublicCatalogManager) *AdminServiceManager {
	return &AdminServiceManager{
		adminServicesPath: adminServicesPath,
		adminSettingsPath: adminSettingsPath,
		adminEnvPath:      adminEnvPath,
		urlsJSONPath:      urlsJSONPath,
		backupDir:         backupDir,
		docker:            docker,
		pubCatalog:        pubCatalog,
		hostIP:            "192.168.1.100",
		dockerServer:      "casavault",
	}
}

func (m *AdminServiceManager) GetState(ctx context.Context) (AdminServicesResponse, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.buildStateLocked(ctx)
}

func (m *AdminServiceManager) Upsert(ctx context.Context, req AdminServiceSaveReq) (AdminServiceSaveResp, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	norm, widgetNode, missingEnv, err := m.validateSaveReqLocked(req)
	if err != nil {
		return AdminServiceSaveResp{}, err
	}

	doc, err := loadYAMLNodeDoc(m.adminServicesPath)
	if err != nil && !os.IsNotExist(err) {
		return AdminServiceSaveResp{}, fmt.Errorf("read admin services.yaml: %w", err)
	}
	if doc == nil || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.SequenceNode {
		doc = &yaml.Node{
			Kind:    yaml.DocumentNode,
			Content: []*yaml.Node{{Kind: yaml.SequenceNode, Tag: "!!seq"}},
		}
	}

	origKey := strings.ToLower(strings.TrimSpace(norm.OriginalName))
	newKey := strings.ToLower(strings.TrimSpace(norm.Name))

	// Guard against duplicate service names
	existingNames := collectServiceNameSet(doc)
	if origKey == "" {
		if existingNames[newKey] {
			return AdminServiceSaveResp{}, fmt.Errorf("service %q already exists on the dashboard", norm.Name)
		}
	} else {
		if !existingNames[origKey] {
			return AdminServiceSaveResp{}, fmt.Errorf("original service %q not found", norm.OriginalName)
		}
		if newKey != origKey && existingNames[newKey] {
			return AdminServiceSaveResp{}, fmt.Errorf("another service named %q already exists", norm.Name)
		}
	}

	m.backupConfigFilesLocked()

	applyAdminServiceNode(doc, norm, widgetNode)

	if err := writeYAMLNodeDocAtomic(m.adminServicesPath, doc); err != nil {
		return AdminServiceSaveResp{}, fmt.Errorf("write admin services.yaml: %w", err)
	}

	activeGroups := extractGroupOrderFromDoc(doc)
	if err := syncAdminSettingsLayout(m.adminSettingsPath, activeGroups, norm.Group, norm.GroupColumns); err != nil {
		return AdminServiceSaveResp{}, fmt.Errorf("update admin settings.yaml: %w", err)
	}

	if m.pubCatalog != nil {
		if err := m.pubCatalog.SyncAdminServiceURL(norm.OriginalName, norm.Name, norm.Href, norm.RemoteURL); err != nil {
			return AdminServiceSaveResp{}, fmt.Errorf("sync urls.json: %w", err)
		}
	}

	state, err := m.buildStateLocked(ctx)
	if err != nil {
		return AdminServiceSaveResp{}, err
	}
	var saved AdminServiceItem
	for _, s := range state.Services {
		if strings.EqualFold(s.Name, norm.Name) {
			saved = s
			break
		}
	}

	verb := "Added"
	if origKey != "" {
		verb = "Updated"
	}
	msg := fmt.Sprintf("%s %s in %s — reload page to view on dashboard", verb, norm.Name, norm.Group)
	if len(missingEnv) > 0 {
		msg = fmt.Sprintf("%s %s (add missing env vars to admin.env & recreate homepage-admin for widget)", verb, norm.Name)
	}
	return AdminServiceSaveResp{
		OK:             true,
		Message:        msg,
		Service:        saved,
		MissingEnvVars: missingEnv,
		State:          state,
	}, nil
}

func (m *AdminServiceManager) Delete(ctx context.Context, name string, alsoRemovePublic bool) (AdminServicesResponse, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	name = strings.TrimSpace(name)
	if name == "" {
		return AdminServicesResponse{}, false, errors.New("service name is required")
	}

	doc, err := loadYAMLNodeDoc(m.adminServicesPath)
	if err != nil {
		return AdminServicesResponse{}, false, fmt.Errorf("read admin services.yaml: %w", err)
	}

	m.backupConfigFilesLocked()

	removed, canonical := removeAdminServiceNode(doc, name)
	if !removed {
		state, _ := m.buildStateLocked(ctx)
		return state, false, nil
	}

	if err := writeYAMLNodeDocAtomic(m.adminServicesPath, doc); err != nil {
		return AdminServicesResponse{}, false, fmt.Errorf("write admin services.yaml: %w", err)
	}

	activeGroups := extractGroupOrderFromDoc(doc)
	if err := syncAdminSettingsLayout(m.adminSettingsPath, activeGroups, "", 0); err != nil {
		return AdminServicesResponse{}, false, fmt.Errorf("update admin settings.yaml: %w", err)
	}

	if m.pubCatalog != nil {
		if alsoRemovePublic {
			_, _, _ = m.pubCatalog.Remove(canonical)
		}
		_ = m.pubCatalog.CleanupAdminServiceURL(canonical)
	}

	state, err := m.buildStateLocked(ctx)
	return state, true, err
}

func (m *AdminServiceManager) SuggestContainerDefaults(name, image string, publicPorts []int) (suggestedName, suggestedIcon string, suggestedPort int, suggestedHref string) {
	suggestedName = humanizeContainerName(name, image)
	slug := iconSlugFromContainer(name, image)
	if slug != "" {
		suggestedIcon = slug + ".png"
	}
	suggestedPort = pickBestWebPort(publicPorts)
	if suggestedPort > 0 {
		scheme := "http"
		if suggestedPort == 443 || suggestedPort == 8443 || suggestedPort == 8006 || suggestedPort == 3001 {
			scheme = "https"
		}
		suggestedHref = fmt.Sprintf("%s://%s:%d", scheme, m.hostIP, suggestedPort)
	}
	return
}

func (m *AdminServiceManager) buildStateLocked(ctx context.Context) (AdminServicesResponse, error) {
	resp := AdminServicesResponse{
		Services:            []AdminServiceItem{},
		Groups:              []AdminGroupInfo{},
		Containers:          []DiscoveredContainer{},
		DefaultHostIP:       m.hostIP,
		DefaultDockerServer: m.dockerServer,
		DualURLs:            []DualURLPair{},
	}

	layoutCols := readAdminSettingsColumns(m.adminSettingsPath)
	urlsCfg := readURLsJSON(m.urlsJSONPath)
	resp.DualURLs = urlsCfg.DualURLServices

	urlByName := make(map[string]DualURLPair)
	urlByLocal := make(map[string]DualURLPair)
	for _, d := range urlsCfg.DualURLServices {
		if d.Name != "" {
			urlByName[strings.ToLower(strings.TrimSpace(d.Name))] = d
		}
		if d.Local != "" {
			urlByLocal[normalizeURLKey(d.Local)] = d
		}
	}

	pubNames := map[string]bool{}
	if m.pubCatalog != nil {
		if cat, err := m.pubCatalog.GetCatalog(); err == nil {
			for _, item := range cat.Services {
				if item.OnPublic {
					pubNames[strings.ToLower(strings.TrimSpace(item.Name))] = true
				}
			}
			if len(cat.DualURLs) > 0 {
				resp.DualURLs = cat.DualURLs
			}
		}
	}

	var dockerContainers []ContainerSummary
	containerStateMap := map[string]string{}
	if m.docker != nil {
		if list, err := m.docker.ListContainers(ctx); err == nil {
			dockerContainers = list
			for _, c := range list {
				containerStateMap[strings.ToLower(c.Name)] = c.State
			}
		}
	}

	doc, err := loadYAMLNodeDoc(m.adminServicesPath)
	if err != nil && !os.IsNotExist(err) {
		return resp, fmt.Errorf("read admin services.yaml: %w", err)
	}

	usedContainers := map[string]string{} // lower(container) -> dashboard service name
	if doc != nil && len(doc.Content) > 0 && doc.Content[0].Kind == yaml.SequenceNode {
		root := doc.Content[0]
		for _, gNode := range root.Content {
			if gNode.Kind != yaml.MappingNode || len(gNode.Content) < 2 {
				continue
			}
			gName := strings.TrimSpace(gNode.Content[0].Value)
			svcSeq := gNode.Content[1]
			count := 0
			if svcSeq.Kind == yaml.SequenceNode {
				for _, sNode := range svcSeq.Content {
					if sNode.Kind != yaml.MappingNode || len(sNode.Content) < 2 {
						continue
					}
					item := parseAdminServiceNode(sNode.Content[0].Value, gName, sNode.Content[1])
					key := strings.ToLower(item.Name)
					if d, ok := urlByName[key]; ok {
						item.RemoteURL = d.Remote
					} else if item.Href != "" {
						if d, ok := urlByLocal[normalizeURLKey(item.Href)]; ok {
							item.RemoteURL = d.Remote
						}
					}
					item.OnPublic = pubNames[key]
					if item.Container != "" {
						usedContainers[strings.ToLower(item.Container)] = item.Name
						item.ContainerState = containerStateMap[strings.ToLower(item.Container)]
					}
					resp.Services = append(resp.Services, item)
					count++
				}
			}
			cols := layoutCols[strings.ToLower(gName)]
			if cols <= 0 {
				cols = 4
			}
			resp.Groups = append(resp.Groups, AdminGroupInfo{
				Name:         gName,
				Columns:      cols,
				ServiceCount: count,
			})
		}
	}

	for _, c := range dockerContainers {
		var pubPorts []int
		for _, p := range c.Ports {
			if p.PublicPort > 0 && p.Type != "udp" {
				pubPorts = append(pubPorts, p.PublicPort)
			}
		}
		sName, sIcon, sPort, sHref := m.SuggestContainerDefaults(c.Name, c.Image, pubPorts)
		dashName, already := usedContainers[strings.ToLower(c.Name)]
		resp.Containers = append(resp.Containers, DiscoveredContainer{
			Name:                 c.Name,
			Image:                c.Image,
			State:                c.State,
			Status:               c.Status,
			SuggestedName:        sName,
			SuggestedIcon:        sIcon,
			SuggestedPort:        sPort,
			SuggestedHref:        sHref,
			AlreadyOnDashboard:   already,
			DashboardServiceName: dashName,
			PublicPorts:          pubPorts,
		})
	}

	sort.SliceStable(resp.Containers, func(i, j int) bool {
		ci, cj := resp.Containers[i], resp.Containers[j]
		isSelfI := ci.Name == "homepage-admin" || ci.Name == "homepage-public"
		isSelfJ := cj.Name == "homepage-admin" || cj.Name == "homepage-public"
		if ci.AlreadyOnDashboard != cj.AlreadyOnDashboard {
			return !ci.AlreadyOnDashboard
		}
		if isSelfI != isSelfJ {
			return !isSelfI
		}
		if (ci.SuggestedPort > 0) != (cj.SuggestedPort > 0) {
			return ci.SuggestedPort > 0
		}
		return strings.ToLower(ci.Name) < strings.ToLower(cj.Name)
	})

	return resp, nil
}

func (m *AdminServiceManager) validateSaveReqLocked(in AdminServiceSaveReq) (AdminServiceSaveReq, *yaml.Node, []string, error) {
	in.OriginalName = trimLimit(in.OriginalName, 80)
	in.Name = trimLimit(in.Name, 80)
	in.Group = trimLimit(in.Group, 80)
	in.Icon = trimLimit(in.Icon, 180)
	in.Href = trimLimit(in.Href, 500)
	in.RemoteURL = trimLimit(in.RemoteURL, 500)
	in.Description = trimLimit(in.Description, 180)
	in.MonitorKind = strings.TrimSpace(in.MonitorKind)
	in.Server = trimLimit(in.Server, 64)
	in.Container = trimLimit(in.Container, 128)
	in.SiteMonitor = trimLimit(in.SiteMonitor, 500)
	in.Ping = trimLimit(in.Ping, 128)
	in.WidgetYAML = strings.TrimSpace(in.WidgetYAML)

	if in.Name == "" {
		return in, nil, nil, errors.New("service name is required")
	}
	if in.Group == "" {
		return in, nil, nil, errors.New("section/group is required")
	}
	if in.Href != "" && !isHTTPURL(in.Href) {
		return in, nil, nil, errors.New("primary URL (href) must start with http:// or https://")
	}
	if in.Href == "" && in.MonitorKind != "docker" && in.MonitorKind != "ping" {
		return in, nil, nil, errors.New("primary URL (href) is required unless using Docker or Ping monitoring")
	}
	if in.RemoteURL != "" {
		if !isHTTPURL(in.RemoteURL) {
			return in, nil, nil, errors.New("remote HTTPS URL must start with http:// or https://")
		}
		if in.Href == "" {
			return in, nil, nil, errors.New("primary LAN URL (href) is required when a Remote HTTPS URL is set")
		}
	}
	if in.GroupColumns <= 0 {
		in.GroupColumns = 4
	}
	if in.GroupColumns > 6 {
		in.GroupColumns = 6
	}

	switch in.MonitorKind {
	case "", "none":
		in.MonitorKind = "none"
		in.Server = ""
		in.Container = ""
		in.SiteMonitor = ""
		in.Ping = ""
	case "docker":
		if !validContainerName.MatchString(in.Container) {
			return in, nil, nil, errors.New("valid Docker container name is required for Docker status/stats")
		}
		if in.Server == "" {
			in.Server = m.dockerServer
		}
		in.SiteMonitor = ""
		in.Ping = ""
	case "siteMonitor":
		if in.SiteMonitor == "" {
			in.SiteMonitor = in.Href
		}
		if !isHTTPURL(in.SiteMonitor) {
			return in, nil, nil, errors.New("siteMonitor URL must start with http:// or https://")
		}
		in.Server = ""
		in.Container = ""
		in.Ping = ""
	case "ping":
		if in.Ping == "" {
			if u, err := url.Parse(in.Href); err == nil {
				in.Ping = u.Hostname()
			}
		}
		if !validPingHostRe.MatchString(in.Ping) {
			return in, nil, nil, errors.New("ping target must be a valid hostname or IP address")
		}
		in.Server = ""
		in.Container = ""
		in.SiteMonitor = ""
	default:
		return in, nil, nil, fmt.Errorf("invalid monitor_kind %q (expected docker, siteMonitor, ping, or none)", in.MonitorKind)
	}

	var widgetNode *yaml.Node
	var missingEnv []string
	if in.WidgetYAML != "" {
		var wDoc yaml.Node
		if err := yaml.Unmarshal([]byte(in.WidgetYAML), &wDoc); err != nil {
			return in, nil, nil, fmt.Errorf("invalid widget YAML/JSON: %w", err)
		}
		if len(wDoc.Content) == 0 || wDoc.Content[0].Kind != yaml.MappingNode {
			return in, nil, nil, errors.New("widget config must be a YAML/JSON mapping (e.g. type: sonarr)")
		}
		widgetNode = wDoc.Content[0]
		// Allow accidental outer `widget:` wrapper cleanly
		if len(widgetNode.Content) == 2 && strings.EqualFold(widgetNode.Content[0].Value, "widget") && widgetNode.Content[1].Kind == yaml.MappingNode {
			widgetNode = widgetNode.Content[1]
		}
		hasType := false
		for i := 0; i+1 < len(widgetNode.Content); i += 2 {
			if widgetNode.Content[i].Value == "type" && strings.TrimSpace(widgetNode.Content[i+1].Value) != "" {
				hasType = true
				break
			}
		}
		if !hasType {
			return in, nil, nil, errors.New("widget config must include a 'type' field (e.g. type: customapi)")
		}
		ensureHomepageVarDoubleQuoted(widgetNode)
		missingEnv = m.findMissingAdminEnvVarsLocked(in.WidgetYAML)
	}

	return in, widgetNode, missingEnv, nil
}

func (m *AdminServiceManager) findMissingAdminEnvVarsLocked(widgetText string) []string {
	matches := homepageVarRefRe.FindAllStringSubmatch(widgetText, -1)
	if len(matches) == 0 {
		return nil
	}
	present := readEnvKeySet(m.adminEnvPath)
	seen := map[string]bool{}
	var missing []string
	for _, match := range matches {
		if len(match) < 2 {
			continue
		}
		k := match[1]
		if seen[k] {
			continue
		}
		seen[k] = true
		if !present[k] {
			missing = append(missing, k)
		}
	}
	sort.Strings(missing)
	return missing
}

// readEnvKeySet reads ONLY env variable names before `=` (never reads or exposes values).
func readEnvKeySet(path string) map[string]bool {
	out := map[string]bool{}
	if path == "" {
		return out
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if idx := strings.IndexByte(line, '='); idx > 0 {
			out[strings.TrimSpace(line[:idx])] = true
		}
	}
	return out
}

func (m *AdminServiceManager) backupConfigFilesLocked() {
	if m.backupDir == "" {
		return
	}
	_ = os.MkdirAll(m.backupDir, 0700)
	ts := time.Now().Format("20060102-150405")
	for _, pair := range [][2]string{
		{m.adminServicesPath, "admin-services.yaml."},
		{m.adminSettingsPath, "admin-settings.yaml."},
	} {
		if pair[0] == "" {
			continue
		}
		if b, err := os.ReadFile(pair[0]); err == nil {
			_ = os.WriteFile(filepath.Join(m.backupDir, pair[1]+ts+".bak"), b, 0600)
		}
		pruneBackups(m.backupDir, pair[1], 20)
	}
}

// ===== YAML NODE HELPERS (PRESERVES COMMENTS, ORDERING & QUOTE STYLES) =====

func loadYAMLNodeDoc(path string) (*yaml.Node, error) {
	if path == "" {
		return nil, os.ErrNotExist
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	return &doc, nil
}

func statUIDGID(path string) (int, int) {
	fi, err := os.Stat(path)
	if err == nil {
		if st, ok := fi.Sys().(*syscall.Stat_t); ok {
			return int(st.Uid), int(st.Gid)
		}
	}
	return 1000, 100
}

func writeYAMLNodeDocAtomic(path string, doc *yaml.Node) error {
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		return err
	}
	if err := enc.Close(); err != nil {
		return err
	}
	uid, gid := statUIDGID(path)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, buf.Bytes(), 0644); err != nil {
		return err
	}
	_ = os.Chown(tmp, uid, gid)
	return os.Rename(tmp, path)
}

func collectServiceNameSet(doc *yaml.Node) map[string]bool {
	out := map[string]bool{}
	if doc == nil || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.SequenceNode {
		return out
	}
	for _, gNode := range doc.Content[0].Content {
		if gNode.Kind != yaml.MappingNode || len(gNode.Content) < 2 || gNode.Content[1].Kind != yaml.SequenceNode {
			continue
		}
		for _, sNode := range gNode.Content[1].Content {
			if sNode.Kind == yaml.MappingNode && len(sNode.Content) >= 2 {
				out[strings.ToLower(strings.TrimSpace(sNode.Content[0].Value))] = true
			}
		}
	}
	return out
}

func parseAdminServiceNode(name, group string, fields *yaml.Node) AdminServiceItem {
	item := AdminServiceItem{
		Name:        strings.TrimSpace(name),
		Group:       strings.TrimSpace(group),
		MonitorKind: "none",
	}
	if fields == nil || fields.Kind != yaml.MappingNode {
		return item
	}
	for i := 0; i+1 < len(fields.Content); i += 2 {
		k := strings.TrimSpace(fields.Content[i].Value)
		v := fields.Content[i+1]
		switch k {
		case "icon":
			item.Icon = strings.TrimSpace(v.Value)
		case "href":
			item.Href = strings.TrimSpace(v.Value)
		case "description":
			item.Description = strings.TrimSpace(v.Value)
		case "server":
			item.Server = strings.TrimSpace(v.Value)
		case "container":
			item.Container = strings.TrimSpace(v.Value)
		case "siteMonitor":
			item.SiteMonitor = strings.TrimSpace(v.Value)
		case "ping":
			item.Ping = strings.TrimSpace(v.Value)
		case "widget":
			item.HasWidget = true
			item.WidgetYAML = encodeNodeSnippet(v)
		}
	}
	switch {
	case item.Container != "" || item.Server != "":
		item.MonitorKind = "docker"
	case item.SiteMonitor != "":
		item.MonitorKind = "siteMonitor"
	case item.Ping != "":
		item.MonitorKind = "ping"
	default:
		item.MonitorKind = "none"
	}
	return item
}

func encodeNodeSnippet(n *yaml.Node) string {
	if n == nil {
		return ""
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(n); err != nil {
		return ""
	}
	_ = enc.Close()
	return strings.TrimSpace(buf.String())
}

func ensureHomepageVarDoubleQuoted(n *yaml.Node) {
	if n == nil {
		return
	}
	if n.Kind == yaml.ScalarNode && strings.Contains(n.Value, "{{HOMEPAGE_VAR_") {
		n.Style = yaml.DoubleQuotedStyle
	}
	for _, ch := range n.Content {
		ensureHomepageVarDoubleQuoted(ch)
	}
}

func setYAMLMapKey(m *yaml.Node, key string, val *yaml.Node) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			if val.Kind == yaml.ScalarNode && m.Content[i+1].Kind == yaml.ScalarNode && m.Content[i+1].Style == yaml.DoubleQuotedStyle {
				val.Style = yaml.DoubleQuotedStyle
			}
			m.Content[i+1] = val
			return
		}
	}
	m.Content = append(m.Content, yamlScalar(key), val)
}

func deleteYAMLMapKey(m *yaml.Node, key string) {
	next := make([]*yaml.Node, 0, len(m.Content))
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			continue
		}
		next = append(next, m.Content[i], m.Content[i+1])
	}
	m.Content = next
}

func populateAdminServiceFields(fields *yaml.Node, req AdminServiceSaveReq, widgetNode *yaml.Node) {
	if req.Icon != "" {
		setYAMLMapKey(fields, "icon", yamlScalar(req.Icon))
	} else {
		deleteYAMLMapKey(fields, "icon")
	}
	if req.Href != "" {
		setYAMLMapKey(fields, "href", yamlScalar(req.Href))
	} else {
		deleteYAMLMapKey(fields, "href")
	}
	if req.Description != "" {
		setYAMLMapKey(fields, "description", yamlScalar(req.Description))
	} else {
		deleteYAMLMapKey(fields, "description")
	}

	deleteYAMLMapKey(fields, "server")
	deleteYAMLMapKey(fields, "container")
	deleteYAMLMapKey(fields, "siteMonitor")
	deleteYAMLMapKey(fields, "ping")

	switch req.MonitorKind {
	case "docker":
		setYAMLMapKey(fields, "server", yamlScalar(req.Server))
		setYAMLMapKey(fields, "container", yamlScalar(req.Container))
	case "siteMonitor":
		setYAMLMapKey(fields, "siteMonitor", yamlScalar(req.SiteMonitor))
	case "ping":
		setYAMLMapKey(fields, "ping", yamlScalar(req.Ping))
	}

	if widgetNode != nil {
		setYAMLMapKey(fields, "widget", widgetNode)
	} else {
		deleteYAMLMapKey(fields, "widget")
	}
}

func applyAdminServiceNode(doc *yaml.Node, req AdminServiceSaveReq, widgetNode *yaml.Node) {
	root := doc.Content[0]
	targetKey := strings.TrimSpace(req.OriginalName)
	if targetKey == "" {
		targetKey = req.Name
	}

	// Check if service already lives in the exact target group (preserve ordering + comments in-place!)
	for _, gNode := range root.Content {
		if gNode.Kind != yaml.MappingNode || len(gNode.Content) < 2 || gNode.Content[1].Kind != yaml.SequenceNode {
			continue
		}
		if !strings.EqualFold(strings.TrimSpace(gNode.Content[0].Value), req.Group) {
			continue
		}
		for _, sNode := range gNode.Content[1].Content {
			if sNode.Kind == yaml.MappingNode && len(sNode.Content) >= 2 && strings.EqualFold(strings.TrimSpace(sNode.Content[0].Value), targetKey) {
				sNode.Content[0].Value = req.Name
				if sNode.Content[1].Kind != yaml.MappingNode {
					sNode.Content[1] = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
				}
				populateAdminServiceFields(sNode.Content[1], req, widgetNode)
				return
			}
		}
	}

	// Otherwise extract existing node (preserving comments/extra fields if moving groups) or build a fresh one
	var movedNode *yaml.Node
	if req.OriginalName != "" {
		nextRoot := make([]*yaml.Node, 0, len(root.Content))
		for _, gNode := range root.Content {
			if gNode.Kind != yaml.MappingNode || len(gNode.Content) < 2 || gNode.Content[1].Kind != yaml.SequenceNode {
				nextRoot = append(nextRoot, gNode)
				continue
			}
			kept := make([]*yaml.Node, 0, len(gNode.Content[1].Content))
			for _, sNode := range gNode.Content[1].Content {
				if movedNode == nil && sNode.Kind == yaml.MappingNode && len(sNode.Content) >= 2 && strings.EqualFold(strings.TrimSpace(sNode.Content[0].Value), req.OriginalName) {
					movedNode = sNode
					continue
				}
				kept = append(kept, sNode)
			}
			if len(kept) > 0 {
				gNode.Content[1].Content = kept
				nextRoot = append(nextRoot, gNode)
			}
		}
		root.Content = nextRoot
	}

	if movedNode == nil {
		movedNode = &yaml.Node{
			Kind:    yaml.MappingNode,
			Tag:     "!!map",
			Content: []*yaml.Node{yamlScalar(req.Name), {Kind: yaml.MappingNode, Tag: "!!map"}},
		}
	} else {
		movedNode.Content[0].Value = req.Name
		if movedNode.Content[1].Kind != yaml.MappingNode {
			movedNode.Content[1] = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		}
	}
	populateAdminServiceFields(movedNode.Content[1], req, widgetNode)

	for _, gNode := range root.Content {
		if gNode.Kind == yaml.MappingNode && len(gNode.Content) >= 2 && strings.EqualFold(strings.TrimSpace(gNode.Content[0].Value), req.Group) {
			if gNode.Content[1].Kind != yaml.SequenceNode {
				gNode.Content[1] = &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
			}
			gNode.Content[1].Content = append(gNode.Content[1].Content, movedNode)
			return
		}
	}

	newGroup := &yaml.Node{
		Kind: yaml.MappingNode,
		Tag:  "!!map",
		Content: []*yaml.Node{
			yamlScalar(req.Group),
			{
				Kind:    yaml.SequenceNode,
				Tag:     "!!seq",
				Content: []*yaml.Node{movedNode},
			},
		},
	}
	root.Content = append(root.Content, newGroup)
}

func removeAdminServiceNode(doc *yaml.Node, name string) (bool, string) {
	if doc == nil || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.SequenceNode {
		return false, name
	}
	root := doc.Content[0]
	removed := false
	canonical := name
	nextRoot := make([]*yaml.Node, 0, len(root.Content))
	for _, gNode := range root.Content {
		if gNode.Kind != yaml.MappingNode || len(gNode.Content) < 2 || gNode.Content[1].Kind != yaml.SequenceNode {
			nextRoot = append(nextRoot, gNode)
			continue
		}
		kept := make([]*yaml.Node, 0, len(gNode.Content[1].Content))
		for _, sNode := range gNode.Content[1].Content {
			if !removed && sNode.Kind == yaml.MappingNode && len(sNode.Content) >= 2 && strings.EqualFold(strings.TrimSpace(sNode.Content[0].Value), name) {
				removed = true
				canonical = strings.TrimSpace(sNode.Content[0].Value)
				continue
			}
			kept = append(kept, sNode)
		}
		if len(kept) > 0 {
			gNode.Content[1].Content = kept
			nextRoot = append(nextRoot, gNode)
		}
	}
	root.Content = nextRoot
	return removed, canonical
}

func extractGroupOrderFromDoc(doc *yaml.Node) []string {
	var groups []string
	if doc == nil || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.SequenceNode {
		return groups
	}
	for _, gNode := range doc.Content[0].Content {
		if gNode.Kind == yaml.MappingNode && len(gNode.Content) >= 2 && gNode.Content[1].Kind == yaml.SequenceNode && len(gNode.Content[1].Content) > 0 {
			groups = append(groups, strings.TrimSpace(gNode.Content[0].Value))
		}
	}
	return groups
}

func readAdminSettingsColumns(path string) map[string]int {
	cols := map[string]int{}
	doc, err := loadYAMLNodeDoc(path)
	if err != nil || doc == nil || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return cols
	}
	root := doc.Content[0]
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value != "layout" || root.Content[i+1].Kind != yaml.MappingNode {
			continue
		}
		ln := root.Content[i+1]
		for j := 0; j+1 < len(ln.Content); j += 2 {
			gName := strings.ToLower(strings.TrimSpace(ln.Content[j].Value))
			gm := ln.Content[j+1]
			if gm.Kind == yaml.MappingNode {
				for k := 0; k+1 < len(gm.Content); k += 2 {
					if gm.Content[k].Value == "columns" {
						if v, err := strconv.Atoi(strings.TrimSpace(gm.Content[k+1].Value)); err == nil && v > 0 {
							cols[gName] = v
						}
					}
				}
			}
		}
	}
	return cols
}

func syncAdminSettingsLayout(path string, activeGroups []string, editedGroup string, editedCols int) error {
	if path == "" {
		return nil
	}
	doc, err := loadYAMLNodeDoc(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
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
	for _, g := range activeGroups {
		activeSet[strings.ToLower(g)] = true
	}

	existingByKey := map[string]*yaml.Node{}
	for i := 0; i+1 < len(layoutNode.Content); i += 2 {
		k := strings.ToLower(strings.TrimSpace(layoutNode.Content[i].Value))
		if activeSet[k] {
			existingByKey[k] = layoutNode.Content[i+1]
		}
	}

	nextContent := make([]*yaml.Node, 0, len(activeGroups)*2)
	for _, g := range activeGroups {
		k := strings.ToLower(g)
		valNode := existingByKey[k]
		if valNode == nil || valNode.Kind != yaml.MappingNode {
			cols := 4
			if editedGroup != "" && strings.EqualFold(g, editedGroup) && editedCols >= 1 && editedCols <= 6 {
				cols = editedCols
			}
			valNode = &yaml.Node{
				Kind: yaml.MappingNode,
				Tag:  "!!map",
				Content: []*yaml.Node{
					yamlScalar("style"), yamlScalar("row"),
					yamlScalar("columns"), yamlIntScalar(strconv.Itoa(cols)),
				},
			}
		} else if editedGroup != "" && strings.EqualFold(g, editedGroup) && editedCols >= 1 && editedCols <= 6 {
			setYAMLMapKey(valNode, "columns", yamlIntScalar(strconv.Itoa(editedCols)))
		}
		nextContent = append(nextContent, yamlScalar(g), valNode)
	}
	layoutNode.Content = nextContent
	return writeYAMLNodeDocAtomic(path, doc)
}

// ===== CONTAINER AUTO-DISCOVERY SUGGESTION HELPERS =====

func humanizeContainerName(name, image string) string {
	s := strings.TrimSpace(name)
	for _, pfx := range []string{"big-bear-", "linuxserver-", "f1-", "lsio-"} {
		if strings.HasPrefix(strings.ToLower(s), pfx) {
			s = s[len(pfx):]
			break
		}
	}
	s = strings.TrimSuffix(s, "_server")
	s = strings.TrimSuffix(s, "-server")
	if idx := strings.Index(s, "-1-"); idx > 0 {
		s = s[:idx]
	}
	if strings.HasSuffix(s, "-1") && len(s) > 2 {
		s = s[:len(s)-2]
	}
	parts := strings.FieldsFunc(s, func(r rune) bool { return r == '-' || r == '_' || r == '.' })
	if len(parts) == 0 && image != "" {
		base := image
		if slash := strings.LastIndex(base, "/"); slash >= 0 {
			base = base[slash+1:]
		}
		if colon := strings.IndexByte(base, ':'); colon >= 0 {
			base = base[:colon]
		}
		parts = strings.FieldsFunc(base, func(r rune) bool { return r == '-' || r == '_' })
	}
	acronyms := map[string]string{
		"pdf": "PDF", "vpn": "VPN", "ui": "UI", "api": "API", "dns": "DNS",
		"it": "IT", "ve": "VE", "db": "DB", "ml": "ML", "ai": "AI",
	}
	for i, p := range parts {
		low := strings.ToLower(p)
		if up, ok := acronyms[low]; ok {
			parts[i] = up
			continue
		}
		if len(p) > 0 {
			parts[i] = strings.ToUpper(p[:1]) + p[1:]
		}
	}
	return strings.Join(parts, " ")
}

func iconSlugFromContainer(name, image string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	if s == "" && image != "" {
		s = strings.ToLower(image)
		if slash := strings.LastIndex(s, "/"); slash >= 0 {
			s = s[slash+1:]
		}
		if colon := strings.IndexByte(s, ':'); colon >= 0 {
			s = s[:colon]
		}
	}
	for _, pfx := range []string{"big-bear-", "linuxserver-", "f1-", "lsio-"} {
		s = strings.TrimPrefix(s, pfx)
	}
	s = strings.TrimSuffix(s, "_server")
	s = strings.TrimSuffix(s, "-server")
	if idx := strings.Index(s, "-1-"); idx > 0 {
		s = s[:idx]
	}
	s = strings.TrimSuffix(s, "-1")
	s = strings.ReplaceAll(s, "_", "-")
	return s
}

func pickBestWebPort(ports []int) int {
	if len(ports) == 0 {
		return 0
	}
	preferred := map[int]int{
		80: 1, 443: 2, 3000: 3, 8080: 4, 8443: 5, 8000: 6, 9000: 7, 3001: 8,
	}
	best := 0
	bestScore := 1 << 30
	for _, p := range ports {
		if p <= 0 {
			continue
		}
		score := 100000 + p
		if pr, ok := preferred[p]; ok {
			score = pr
		} else if p >= 1024 && p <= 49151 {
			score = 1000 + p
		}
		if score < bestScore {
			bestScore = score
			best = p
		}
	}
	return best
}
