package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	defaultPortainerDataDir = "/DATA/AppData/portainer"
	maxComposeFileBytes     = 512 * 1024
	maxJobOutputBytes       = 64 * 1024
	maxJobHistory           = 24
)

var (
	validStackName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)
	ErrStackBusy   = errors.New("another stack action is already running for this stack")
)

type StackContainer struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Label     string `json:"label"`
	Service   string `json:"service"`
	Image     string `json:"image"`
	State     string `json:"state"`
	Status    string `json:"status"`
	Protected bool   `json:"protected"`
	OnDemand  bool   `json:"on_demand"`
}

type StackInfo struct {
	Name            string           `json:"name"`
	Source          string           `json:"source"` // portainer | casaos | compose
	Status          string           `json:"status"` // running | partial | stopped
	WorkingDir      string           `json:"working_dir"`
	ConfigFile      string           `json:"config_file"`
	AllConfigFiles  []string         `json:"all_config_files,omitempty"`
	EnvFiles        []string         `json:"env_files,omitempty"` // filenames only, NEVER contents
	ConfigExists    bool             `json:"config_exists"`
	Editable        bool             `json:"editable"`
	Protected       bool             `json:"protected"`
	RunningCount    int              `json:"running_count"`
	TotalCount      int              `json:"total_count"`
	Containers      []StackContainer `json:"containers"`
	ActiveJobID     string           `json:"active_job_id,omitempty"`
	ActiveJobAction string           `json:"active_job_action,omitempty"`
}

type StackConfigResponse struct {
	Name         string   `json:"name"`
	Source       string   `json:"source"`
	ConfigFile   string   `json:"config_file"`
	WorkingDir   string   `json:"working_dir"`
	Content      string   `json:"content"`
	EnvFiles     []string `json:"env_files,omitempty"`
	Protected    bool     `json:"protected"`
	LastModified string   `json:"last_modified,omitempty"`
}

type StackJob struct {
	ID         string `json:"id"`
	Stack      string `json:"stack"`
	Action     string `json:"action"`
	Status     string `json:"status"` // running | done | error
	Output     string `json:"output"`
	Error      string `json:"error,omitempty"`
	StartedAt  string `json:"started_at"`
	FinishedAt string `json:"finished_at,omitempty"`
	DurationMs int64  `json:"duration_ms,omitempty"`
}

type StackSaveResult struct {
	OK      bool      `json:"ok"`
	Valid   bool      `json:"valid"`
	Message string    `json:"message"`
	Job     *StackJob `json:"job,omitempty"`
}

type composeRunnerFunc func(ctx context.Context, workDir string, args []string, onLine func(string)) (string, error)

type StackManager struct {
	docker           *DockerClient
	backupDir        string
	portainerDataDir string
	onActionComplete func(stackName string, containers []StackContainer)
	composeRunner    composeRunnerFunc

	mu         sync.Mutex
	activeJobs map[string]string    // lower(stack) -> active job ID
	jobs       map[string]*StackJob // job ID -> job record
	jobOrder   []string             // chronological IDs for trimming
}

func NewStackManager(docker *DockerClient, backupDir, portainerDataDir string, onActionComplete func(stackName string, containers []StackContainer)) *StackManager {
	if strings.TrimSpace(portainerDataDir) == "" {
		portainerDataDir = defaultPortainerDataDir
	}
	if docker != nil && strings.TrimSpace(docker.portainerDataDir) == "" {
		docker.portainerDataDir = portainerDataDir
	}
	if strings.TrimSpace(backupDir) == "" {
		backupDir = "/var/lib/casavault-home/backups"
	}
	sm := &StackManager{
		docker:           docker,
		backupDir:        backupDir,
		portainerDataDir: portainerDataDir,
		onActionComplete: onActionComplete,
		activeJobs:       make(map[string]string),
		jobs:             make(map[string]*StackJob),
	}
	sm.composeRunner = defaultComposeRunner
	return sm
}

// resolveHostComposePath maps Portainer container-internal /data/compose paths onto the host filesystem.
func resolveHostComposePath(raw, portainerDataDir string) string {
	p := strings.TrimSpace(raw)
	if p == "" {
		return ""
	}
	if strings.TrimSpace(portainerDataDir) == "" {
		portainerDataDir = defaultPortainerDataDir
	}
	if p == "/data" {
		return filepath.Clean(portainerDataDir)
	}
	if strings.HasPrefix(p, "/data/compose/") || p == "/data/compose" {
		rel := strings.TrimPrefix(p, "/data/")
		return filepath.Join(portainerDataDir, rel)
	}
	return filepath.Clean(p)
}

func resolveHostComposePathList(raw, portainerDataDir string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	parts := splitConfigFiles(raw)
	if len(parts) == 0 {
		return ""
	}
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		out = append(out, resolveHostComposePath(p, portainerDataDir))
	}
	return strings.Join(out, ",")
}

func splitConfigFiles(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		p := strings.TrimSpace(part)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func classifyStackSource(cfgFiles, wdir, portainerDataDir string) string {
	combined := strings.ToLower(cfgFiles + " " + wdir)
	pCompose := ""
	if strings.TrimSpace(portainerDataDir) != "" {
		pCompose = strings.ToLower(filepath.Clean(filepath.Join(portainerDataDir, "compose")))
	}
	switch {
	case strings.Contains(combined, "/portainer/compose/") || strings.Contains(combined, "/data/compose/") || (pCompose != "" && strings.Contains(combined, pCompose)):
		return "portainer"
	case strings.Contains(combined, "/casaos/apps/"):
		return "casaos"
	default:
		return "compose"
	}
}

func isAllowedComposeFile(path string) bool {
	if strings.TrimSpace(path) == "" || !filepath.IsAbs(path) {
		return false
	}
	ext := strings.ToLower(filepath.Ext(path))
	return ext == ".yml" || ext == ".yaml"
}

func (m *StackManager) ListStacks(ctx context.Context) ([]StackInfo, error) {
	if m.docker == nil {
		return nil, errors.New("docker client not configured")
	}
	containers, err := m.docker.ListContainers(ctx)
	if err != nil {
		return nil, err
	}

	grouped := make(map[string][]ContainerSummary)
	var projNames []string
	for _, c := range containers {
		if c.Project == "" {
			continue
		}
		if _, exists := grouped[c.Project]; !exists {
			projNames = append(projNames, c.Project)
		}
		grouped[c.Project] = append(grouped[c.Project], c)
	}

	m.mu.Lock()
	activeSnapshot := make(map[string]StackJob, len(m.activeJobs))
	for k, jid := range m.activeJobs {
		if j, ok := m.jobs[jid]; ok {
			activeSnapshot[k] = *j
		}
	}
	m.mu.Unlock()

	stacks := make([]StackInfo, 0, len(projNames))
	for _, proj := range projNames {
		members := grouped[proj]
		var rawWdir, rawCfg string
		runningCount := 0
		isProtected := strings.EqualFold(proj, "homepage")
		scList := make([]StackContainer, 0, len(members))

		for _, c := range members {
			if rawWdir == "" && c.WorkingDir != "" {
				rawWdir = resolveHostComposePath(c.WorkingDir, m.portainerDataDir)
			}
			if rawCfg == "" && c.ConfigFiles != "" {
				rawCfg = resolveHostComposePathList(c.ConfigFiles, m.portainerDataDir)
			}
			if c.State == "running" {
				runningCount++
			}
			if c.Protected {
				isProtected = true
			}
			scList = append(scList, StackContainer{
				ID:        c.ID,
				Name:      c.Name,
				Label:     c.Label,
				Service:   c.Service,
				Image:     c.Image,
				State:     c.State,
				Status:    c.Status,
				Protected: c.Protected,
				OnDemand:  c.OnDemand,
			})
		}

		sort.Slice(scList, func(i, j int) bool {
			return strings.ToLower(scList[i].Name) < strings.ToLower(scList[j].Name)
		})

		allCfgFiles := splitConfigFiles(rawCfg)
		if rawWdir == "" && len(allCfgFiles) > 0 {
			rawWdir = filepath.Dir(allCfgFiles[0])
		}

		primaryCfg, existingCfgs, configExists, editable := m.resolveStackFiles(rawWdir, allCfgFiles)
		envFiles := findEnvFilenames(rawWdir)
		src := classifyStackSource(strings.Join(allCfgFiles, ","), rawWdir, m.portainerDataDir)

		st := "stopped"
		if runningCount == len(scList) && len(scList) > 0 {
			st = "running"
		} else if runningCount > 0 {
			st = "partial"
		}

		info := StackInfo{
			Name:           proj,
			Source:         src,
			Status:         st,
			WorkingDir:     rawWdir,
			ConfigFile:     primaryCfg,
			AllConfigFiles: existingCfgs,
			EnvFiles:       envFiles,
			ConfigExists:   configExists,
			Editable:       editable,
			Protected:      isProtected,
			RunningCount:   runningCount,
			TotalCount:     len(scList),
			Containers:     scList,
		}
		if aj, ok := activeSnapshot[strings.ToLower(proj)]; ok && aj.Status == "running" {
			info.ActiveJobID = aj.ID
			info.ActiveJobAction = aj.Action
		}
		stacks = append(stacks, info)
	}

	sort.Slice(stacks, func(i, j int) bool {
		multiI := stacks[i].TotalCount > 1
		multiJ := stacks[j].TotalCount > 1
		if multiI != multiJ {
			return multiI
		}
		upI := stacks[i].RunningCount > 0
		upJ := stacks[j].RunningCount > 0
		if upI != upJ {
			return upI
		}
		return strings.ToLower(stacks[i].Name) < strings.ToLower(stacks[j].Name)
	})

	return stacks, nil
}

func (m *StackManager) resolveStackFiles(wdir string, labeled []string) (primary string, allExisting []string, exists bool, editable bool) {
	seen := make(map[string]bool)
	for _, f := range labeled {
		cf := filepath.Clean(f)
		if seen[cf] {
			continue
		}
		if fi, err := os.Stat(cf); err == nil && fi.Mode().IsRegular() {
			seen[cf] = true
			allExisting = append(allExisting, cf)
		}
	}
	if len(allExisting) == 0 && wdir != "" {
		for _, cand := range []string{"docker-compose.yml", "docker-compose.yaml", "compose.yml", "compose.yaml"} {
			cf := filepath.Join(wdir, cand)
			if fi, err := os.Stat(cf); err == nil && fi.Mode().IsRegular() {
				allExisting = append(allExisting, cf)
				break
			}
		}
	}
	if len(allExisting) == 0 {
		if len(labeled) > 0 {
			primary = filepath.Clean(labeled[0])
		}
		return primary, nil, false, false
	}
	primary = allExisting[0]
	exists = true
	if isAllowedComposeFile(primary) {
		if fi, err := os.Stat(primary); err == nil && fi.Mode().IsRegular() && fi.Size() <= maxComposeFileBytes {
			editable = true
		}
	}
	return primary, allExisting, exists, editable
}

// findEnvFilenames ONLY checks existence of known env filenames; NEVER reads file contents.
func findEnvFilenames(wdir string) []string {
	if wdir == "" {
		return nil
	}
	var out []string
	for _, name := range []string{".env", "admin.env", "stack.env"} {
		if fi, err := os.Stat(filepath.Join(wdir, name)); err == nil && fi.Mode().IsRegular() {
			out = append(out, name)
		}
	}
	return out
}

func (m *StackManager) findStack(ctx context.Context, stackName string) (StackInfo, error) {
	stackName = strings.TrimSpace(stackName)
	if !validStackName.MatchString(stackName) {
		return StackInfo{}, errors.New("invalid stack name")
	}
	stacks, err := m.ListStacks(ctx)
	if err != nil {
		return StackInfo{}, err
	}
	for _, s := range stacks {
		if s.Name == stackName {
			return s, nil
		}
	}
	for _, s := range stacks {
		if strings.EqualFold(s.Name, stackName) {
			return s, nil
		}
	}
	return StackInfo{}, fmt.Errorf("stack %q not found", stackName)
}

func (m *StackManager) GetConfig(ctx context.Context, stackName string) (StackConfigResponse, error) {
	st, err := m.findStack(ctx, stackName)
	if err != nil {
		return StackConfigResponse{}, err
	}
	if !st.ConfigExists || !st.Editable || !isAllowedComposeFile(st.ConfigFile) {
		return StackConfigResponse{}, fmt.Errorf("compose file for stack %q is not available for editing", st.Name)
	}
	fi, err := os.Stat(st.ConfigFile)
	if err != nil {
		return StackConfigResponse{}, err
	}
	if fi.Size() > maxComposeFileBytes {
		return StackConfigResponse{}, errors.New("compose file exceeds 512 KiB safety limit")
	}
	raw, err := os.ReadFile(st.ConfigFile)
	if err != nil {
		return StackConfigResponse{}, err
	}
	return StackConfigResponse{
		Name:         st.Name,
		Source:       st.Source,
		ConfigFile:   st.ConfigFile,
		WorkingDir:   st.WorkingDir,
		Content:      string(raw),
		EnvFiles:     st.EnvFiles,
		Protected:    st.Protected,
		LastModified: fi.ModTime().UTC().Format(time.RFC3339),
	}, nil
}

func (m *StackManager) SaveConfig(ctx context.Context, stackName, content string, validateOnly, deploy bool) (StackSaveResult, error) {
	st, err := m.findStack(ctx, stackName)
	if err != nil {
		return StackSaveResult{}, err
	}
	if !st.ConfigExists || !st.Editable || !isAllowedComposeFile(st.ConfigFile) {
		return StackSaveResult{}, fmt.Errorf("compose file for stack %q is not editable", st.Name)
	}
	if strings.TrimSpace(content) == "" {
		return StackSaveResult{}, errors.New("compose YAML content cannot be empty")
	}
	if len(content) > maxComposeFileBytes {
		return StackSaveResult{}, errors.New("compose YAML exceeds 512 KiB limit")
	}

	// 1. Parse YAML syntax first
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(content), &doc); err != nil {
		return StackSaveResult{}, fmt.Errorf("invalid YAML syntax: %w", err)
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return StackSaveResult{}, errors.New("compose file root must be a YAML mapping")
	}

	// Reject edits while another stack deployment is in flight (except validateOnly)
	if !validateOnly {
		m.mu.Lock()
		if jid, busy := m.activeJobs[strings.ToLower(st.Name)]; busy {
			if j, ok := m.jobs[jid]; ok && j.Status == "running" {
				m.mu.Unlock()
				return StackSaveResult{}, ErrStackBusy
			}
		}
		m.mu.Unlock()
	}

	// 2. Validate via `docker compose config --quiet` using a temp file inside stack.WorkingDir
	var rb [4]byte
	_, _ = rand.Read(rb[:])
	tmpValidate := filepath.Join(st.WorkingDir, ".casavault-validate-"+hex.EncodeToString(rb[:])+".yml")
	if err := os.WriteFile(tmpValidate, []byte(content), 0600); err != nil {
		return StackSaveResult{}, fmt.Errorf("write validation temp file: %w", err)
	}
	defer os.Remove(tmpValidate)

	valArgs := m.buildComposeArgs(st, []string{tmpValidate}, "config", "--quiet")
	vCtx, vCancel := context.WithTimeout(ctx, 20*time.Second)
	out, vErr := m.composeRunner(vCtx, st.WorkingDir, valArgs, nil)
	vCancel()
	if vErr != nil {
		detail := strings.TrimSpace(out)
		if detail == "" {
			detail = vErr.Error()
		}
		return StackSaveResult{}, fmt.Errorf("docker compose validation failed: %s", detail)
	}

	if validateOnly {
		return StackSaveResult{
			OK:      true,
			Valid:   true,
			Message: "Compose YAML is valid (docker compose config passed)",
		}, nil
	}

	// 3. Backup existing compose file (0600) and prune older backups (keep newest 20 per stack)
	if m.backupDir != "" {
		_ = os.MkdirAll(m.backupDir, 0700)
		ts := time.Now().Format("20060102-150405")
		prefix := fmt.Sprintf("stack-%s-", st.Name)
		bakPath := filepath.Join(m.backupDir, prefix+ts+".yml.bak")
		if orig, err := os.ReadFile(st.ConfigFile); err == nil {
			_ = os.WriteFile(bakPath, orig, 0600)
		}
		pruneBackups(m.backupDir, prefix, 20)
	}

	// 4. Preserve exact file mode & ownership, write atomically
	mode := os.FileMode(0644)
	uid, gid := -1, -1
	if fi, err := os.Stat(st.ConfigFile); err == nil {
		mode = fi.Mode().Perm()
		if sys, ok := fi.Sys().(*syscall.Stat_t); ok {
			uid = int(sys.Uid)
			gid = int(sys.Gid)
		}
	}
	if !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	tmpWrite := st.ConfigFile + ".cvtmp"
	if err := os.WriteFile(tmpWrite, []byte(content), mode); err != nil {
		return StackSaveResult{}, fmt.Errorf("write compose temp file: %w", err)
	}
	_ = os.Chmod(tmpWrite, mode)
	if uid >= 0 && gid >= 0 {
		_ = os.Chown(tmpWrite, uid, gid)
	}
	if err := os.Rename(tmpWrite, st.ConfigFile); err != nil {
		_ = os.Remove(tmpWrite)
		return StackSaveResult{}, fmt.Errorf("replace compose file: %w", err)
	}

	if deploy {
		job, err := m.StartAction(ctx, st.Name, "redeploy")
		if err != nil {
			return StackSaveResult{
				OK:      true,
				Valid:   true,
				Message: fmt.Sprintf("Saved %s, but deploy could not start: %v", filepath.Base(st.ConfigFile), err),
			}, err
		}
		return StackSaveResult{
			OK:      true,
			Valid:   true,
			Message: fmt.Sprintf("Saved %s and started redeploy (%s)", filepath.Base(st.ConfigFile), st.Name),
			Job:     &job,
		}, nil
	}

	return StackSaveResult{
		OK:      true,
		Valid:   true,
		Message: fmt.Sprintf("Saved %s (validated & backed up)", filepath.Base(st.ConfigFile)),
	}, nil
}

func (m *StackManager) StartAction(ctx context.Context, stackName, action string) (StackJob, error) {
	action = strings.TrimSpace(strings.ToLower(action))
	switch action {
	case "start", "stop", "restart", "pull-restart", "redeploy":
	default:
		return StackJob{}, errors.New("unsupported stack action (expected start, stop, restart, pull-restart, or redeploy)")
	}

	st, err := m.findStack(ctx, stackName)
	if err != nil {
		return StackJob{}, err
	}
	if !st.ConfigExists || st.ConfigFile == "" {
		return StackJob{}, fmt.Errorf("compose file for stack %q not found on disk", st.Name)
	}

	// Build exact docker compose steps without shell interpolation
	var steps [][]string
	var waitParents []string
	switch action {
	case "start":
		steps = [][]string{m.buildComposeArgs(st, st.AllConfigFiles, "up", "-d", "--no-recreate")}
	case "stop":
		steps = [][]string{m.buildComposeArgs(st, st.AllConfigFiles, "stop", "-t", "20")}
	case "restart":
		if st.RunningCount > 0 {
			parents, _ := parseServiceNetworkParents(st.AllConfigFiles)
			if len(parents) > 0 {
				parentSet := make(map[string]bool, len(parents))
				for _, p := range parents {
					parentSet[p] = true
				}
				otherSet := make(map[string]bool)
				var others []string
				for _, c := range st.Containers {
					svc := strings.TrimSpace(c.Service)
					if svc == "" {
						continue
					}
					if parentSet[svc] {
						waitParents = append(waitParents, c.Name)
						continue
					}
					if !otherSet[svc] {
						otherSet[svc] = true
						others = append(others, svc)
					}
				}
				sort.Strings(others)
				if len(others) > 0 {
					steps = [][]string{
						m.buildComposeArgs(st, st.AllConfigFiles, append([]string{"restart", "-t", "20"}, parents...)...),
						m.buildComposeArgs(st, st.AllConfigFiles, append([]string{"restart", "-t", "20"}, others...)...),
					}
				}
			}
			if len(steps) == 0 {
				waitParents = nil
				steps = [][]string{m.buildComposeArgs(st, st.AllConfigFiles, "restart", "-t", "20")}
			}
		} else {
			steps = [][]string{m.buildComposeArgs(st, st.AllConfigFiles, "up", "-d", "--no-recreate")}
		}
	case "pull-restart":
		steps = [][]string{
			m.buildComposeArgs(st, st.AllConfigFiles, "pull"),
			m.buildComposeArgs(st, st.AllConfigFiles, "up", "-d"),
		}
	case "redeploy":
		steps = [][]string{m.buildComposeArgs(st, st.AllConfigFiles, "up", "-d")}
	}

	jobID := newJobID()
	now := time.Now()
	job := &StackJob{
		ID:        jobID,
		Stack:     st.Name,
		Action:    action,
		Status:    "running",
		Output:    fmt.Sprintf("$ docker compose -p %s [%s]\n", st.Name, action),
		StartedAt: now.UTC().Format(time.RFC3339),
	}

	key := strings.ToLower(st.Name)
	m.mu.Lock()
	if prevID, exists := m.activeJobs[key]; exists {
		if pj, ok := m.jobs[prevID]; ok && pj.Status == "running" {
			m.mu.Unlock()
			return StackJob{}, ErrStackBusy
		}
	}
	m.activeJobs[key] = jobID
	m.jobs[jobID] = job
	m.jobOrder = append(m.jobOrder, jobID)
	m.trimJobsLocked()
	snapshot := *job
	m.mu.Unlock()

	timeout := 3 * time.Minute
	if action == "pull-restart" {
		timeout = 10 * time.Minute
	}

	go m.runJob(jobID, key, st, steps, waitParents, timeout, now)
	return snapshot, nil
}

func (m *StackManager) GetJob(jobID string) (StackJob, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, ok := m.jobs[strings.TrimSpace(jobID)]
	if !ok {
		return StackJob{}, false
	}
	return *j, true
}

func (m *StackManager) runJob(jobID, stackKey string, st StackInfo, steps [][]string, waitParents []string, timeout time.Duration, started time.Time) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	appendLine := func(line string) {
		m.mu.Lock()
		defer m.mu.Unlock()
		j, ok := m.jobs[jobID]
		if !ok {
			return
		}
		j.Output = appendBoundedOutput(j.Output, line+"\n", maxJobOutputBytes)
	}

	var runErr error
	for idx, args := range steps {
		if idx > 0 {
			if len(waitParents) > 0 && m.docker != nil {
				appendLine("→ Waiting for parent container(s) to be ready: " + strings.Join(waitParents, ", "))
				for _, cname := range waitParents {
					if wErr := m.docker.WaitContainerReady(ctx, cname, 30*time.Second); wErr != nil {
						appendLine("WARN: " + wErr.Error())
					}
				}
				appendLine("→ Step 2: restarting dependent/remaining services")
			} else {
				appendLine("→ Step 2: docker compose up -d")
			}
		}
		_, err := m.composeRunner(ctx, st.WorkingDir, args, appendLine)
		if err != nil {
			runErr = err
			break
		}
	}

	finished := time.Now()
	m.mu.Lock()
	if cur, ok := m.activeJobs[stackKey]; ok && cur == jobID {
		delete(m.activeJobs, stackKey)
	}
	if j, ok := m.jobs[jobID]; ok {
		j.FinishedAt = finished.UTC().Format(time.RFC3339)
		j.DurationMs = finished.Sub(started).Milliseconds()
		if runErr != nil {
			j.Status = "error"
			j.Error = runErr.Error()
			j.Output = appendBoundedOutput(j.Output, "ERROR: "+runErr.Error()+"\n", maxJobOutputBytes)
		} else {
			j.Status = "done"
			j.Output = appendBoundedOutput(j.Output, "✓ Completed.\n", maxJobOutputBytes)
		}
	}
	m.mu.Unlock()

	if m.onActionComplete != nil {
		m.onActionComplete(st.Name, st.Containers)
	}
}

func parseServiceNetworkParents(composeFiles []string) (parents []string, dependents map[string]bool) {
	dependents = make(map[string]bool)
	parentSeen := make(map[string]bool)
	for _, f := range composeFiles {
		raw, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var parsed struct {
			Services map[string]struct {
				NetworkMode string `yaml:"network_mode"`
			} `yaml:"services"`
		}
		if err := yaml.Unmarshal(raw, &parsed); err != nil {
			continue
		}
		for svcName, svc := range parsed.Services {
			nm := strings.TrimSpace(svc.NetworkMode)
			if len(nm) >= 8 && strings.EqualFold(nm[:8], "service:") {
				parent := strings.TrimSpace(nm[8:])
				if parent != "" {
					dependents[svcName] = true
					if !parentSeen[parent] {
						parentSeen[parent] = true
						parents = append(parents, parent)
					}
				}
			}
		}
	}
	sort.Strings(parents)
	return parents, dependents
}

func (m *StackManager) buildComposeArgs(st StackInfo, files []string, subArgs ...string) []string {
	args := []string{"--project-name", st.Name}
	if st.WorkingDir != "" {
		args = append(args, "--project-directory", st.WorkingDir)
	}
	for _, f := range files {
		args = append(args, "-f", f)
	}
	args = append(args, subArgs...)
	return args
}

func (m *StackManager) trimJobsLocked() {
	for len(m.jobOrder) > maxJobHistory {
		oldest := m.jobOrder[0]
		if j, ok := m.jobs[oldest]; ok && j.Status == "running" {
			break
		}
		m.jobOrder = m.jobOrder[1:]
		delete(m.jobs, oldest)
	}
}

func appendBoundedOutput(existing, chunk string, limit int) string {
	combined := existing + chunk
	if len(combined) <= limit {
		return combined
	}
	trimmed := combined[len(combined)-limit:]
	if nl := strings.IndexByte(trimmed, '\n'); nl >= 0 && nl < 256 {
		trimmed = trimmed[nl+1:]
	}
	return "...(truncated)\n" + trimmed
}

func newJobID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return "job-" + hex.EncodeToString(b[:])
}

func pruneBackups(dir, prefix string, keepMax int) {
	if dir == "" || prefix == "" || keepMax <= 0 {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	var matched []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasPrefix(name, prefix) && strings.HasSuffix(name, ".bak") {
			matched = append(matched, name)
		}
	}
	if len(matched) <= keepMax {
		return
	}
	// Timestamp format YYYYMMDD-HHMMSS sorts chronologically in descending order.
	sort.Sort(sort.Reverse(sort.StringSlice(matched)))
	for _, oldName := range matched[keepMax:] {
		_ = os.Remove(filepath.Join(dir, oldName))
	}
}

func defaultComposeRunner(ctx context.Context, workDir string, args []string, onLine func(string)) (string, error) {
	dockerBin := "/usr/bin/docker"
	if _, err := os.Stat(dockerBin); err != nil {
		if resolved, lpErr := exec.LookPath("docker"); lpErr == nil {
			dockerBin = resolved
		}
	}
	cmdArgs := append([]string{"compose"}, args...)
	cmd := exec.CommandContext(ctx, dockerBin, cmdArgs...)
	if workDir != "" {
		cmd.Dir = workDir
	}

	if onLine == nil {
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	pr, pw := io.Pipe()
	cmd.Stdout = pw
	cmd.Stderr = pw
	if err := cmd.Start(); err != nil {
		_ = pw.Close()
		_ = pr.Close()
		return "", err
	}

	var buf bytes.Buffer
	doneRead := make(chan struct{})
	go func() {
		defer close(doneRead)
		sc := bufio.NewScanner(pr)
		sc.Buffer(make([]byte, 4096), 64*1024)
		for sc.Scan() {
			line := sc.Text()
			if buf.Len() < maxJobOutputBytes {
				buf.WriteString(line)
				buf.WriteByte('\n')
			}
			onLine(line)
		}
	}()

	waitErr := cmd.Wait()
	_ = pw.Close()
	<-doneRead
	_ = pr.Close()
	return buf.String(), waitErr
}
