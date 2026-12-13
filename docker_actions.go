package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type ContainerPort struct {
	IP          string `json:"ip,omitempty"`
	PrivatePort int    `json:"private_port"`
	PublicPort  int    `json:"public_port,omitempty"`
	Type        string `json:"type"`
}

type ContainerInspectInfo struct {
	Name         string `json:"name"`
	Image        string `json:"image"`
	Running      bool   `json:"running"`
	NetworkMode  string `json:"network_mode"`
	PublicPorts  []int  `json:"public_ports"`
	ExposedPorts []int  `json:"exposed_ports"`
}

var validContainerName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)

var protectedContainers = map[string]bool{
	"gluetun":         true,
	"immich_postgres": true,
	"portainer":       true,
	"homepage-admin":  true,
}

var onDemandContainers = map[string]struct {
	Label string
	Port  string
}{
	"speedtest-librespeed-1-speedtest-librespeed-1-1": {Label: "LibreSpeed", Port: "32773"},
	"big-bear-stirling-pdf":                           {Label: "Stirling PDF", Port: "32771"},
	"f1-remote-chrome":                                {Label: "Remote Chrome", Port: "3001"},
	"convertx":                                        {Label: "ConvertX", Port: "3333"},
	"big-bear-it-tools":                               {Label: "IT-Tools", Port: "32770"},
	"nextcloud":                                       {Label: "Nextcloud", Port: "10081"},
}

type ContainerSummary struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Label       string          `json:"label"`
	Image       string          `json:"image"`
	State       string          `json:"state"`
	Status      string          `json:"status"`
	Project     string          `json:"project"`
	Service     string          `json:"service,omitempty"`
	WorkingDir  string          `json:"working_dir,omitempty"`
	ConfigFiles string          `json:"config_files,omitempty"`
	StackSource string          `json:"stack_source,omitempty"`
	Protected   bool            `json:"protected"`
	OnDemand    bool            `json:"on_demand"`
	Ports       []ContainerPort `json:"ports,omitempty"`
}

type DockerClient struct {
	http             *http.Client
	portainerDataDir string
	waitPollInterval time.Duration
}

func NewDockerClient(sockPath string) *DockerClient {
	if sockPath == "" {
		sockPath = "/var/run/docker.sock"
	}
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", sockPath)
		},
		MaxIdleConns:        16,
		MaxIdleConnsPerHost: 8,
		IdleConnTimeout:     30 * time.Second,
	}
	return &DockerClient{
		http: &http.Client{
			Transport: tr,
			Timeout:   45 * time.Second,
		},
	}
}

func (dc *DockerClient) ListContainers(ctx context.Context) ([]ContainerSummary, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://docker/containers/json?all=1", nil)
	if err != nil {
		return nil, err
	}
	resp, err := dc.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("docker list HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var raw []struct {
		ID     string            `json:"Id"`
		Names  []string          `json:"Names"`
		Image  string            `json:"Image"`
		State  string            `json:"State"`
		Status string            `json:"Status"`
		Labels map[string]string `json:"Labels"`
		Ports  []struct {
			IP          string `json:"IP"`
			PrivatePort int    `json:"PrivatePort"`
			PublicPort  int    `json:"PublicPort"`
			Type        string `json:"Type"`
		} `json:"Ports"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return nil, err
	}

	out := make([]ContainerSummary, 0, len(raw))
	for _, c := range raw {
		name := ""
		if len(c.Names) > 0 {
			name = strings.TrimPrefix(c.Names[0], "/")
		}
		if name == "" {
			continue
		}
		label := name
		od, isOD := onDemandContainers[name]
		if isOD {
			label = od.Label
		}
		shortID := c.ID
		if len(shortID) > 12 {
			shortID = shortID[:12]
		}
		seenPorts := make(map[string]bool)
		ports := make([]ContainerPort, 0, len(c.Ports))
		for _, p := range c.Ports {
			pt := strings.ToLower(strings.TrimSpace(p.Type))
			if pt == "" {
				pt = "tcp"
			}
			key := fmt.Sprintf("%d:%d:%s", p.PublicPort, p.PrivatePort, pt)
			if seenPorts[key] {
				continue
			}
			seenPorts[key] = true
			ports = append(ports, ContainerPort{
				IP:          p.IP,
				PrivatePort: p.PrivatePort,
				PublicPort:  p.PublicPort,
				Type:        pt,
			})
		}
		sort.Slice(ports, func(i, j int) bool {
			piHas := ports[i].PublicPort > 0
			pjHas := ports[j].PublicPort > 0
			if piHas != pjHas {
				return piHas
			}
			if ports[i].Type != ports[j].Type {
				return ports[i].Type == "tcp"
			}
			if ports[i].PublicPort != ports[j].PublicPort {
				return ports[i].PublicPort < ports[j].PublicPort
			}
			return ports[i].PrivatePort < ports[j].PrivatePort
		})
		project := strings.TrimSpace(c.Labels["com.docker.compose.project"])
		service := strings.TrimSpace(c.Labels["com.docker.compose.service"])
		pDir := dc.portainerDataDir
		if strings.TrimSpace(pDir) == "" {
			pDir = defaultPortainerDataDir
		}
		wdir := resolveHostComposePath(strings.TrimSpace(c.Labels["com.docker.compose.project.working_dir"]), pDir)
		cfgFiles := resolveHostComposePathList(strings.TrimSpace(c.Labels["com.docker.compose.project.config_files"]), pDir)
		stackSrc := ""
		if project != "" {
			stackSrc = classifyStackSource(cfgFiles, wdir, pDir)
		}
		out = append(out, ContainerSummary{
			ID:          shortID,
			Name:        name,
			Label:       label,
			Image:       c.Image,
			State:       c.State,
			Status:      c.Status,
			Project:     project,
			Service:     service,
			WorkingDir:  wdir,
			ConfigFiles: cfgFiles,
			StackSource: stackSrc,
			Protected:   protectedContainers[name],
			OnDemand:    isOD,
			Ports:       ports,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].OnDemand != out[j].OnDemand {
			return out[i].OnDemand
		}
		if out[i].State != out[j].State {
			return out[i].State == "running"
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

// GetContainerPID inspects a container over the Docker unix socket and returns its host PID and running state.
func (dc *DockerClient) GetContainerPID(ctx context.Context, name string) (int, bool, error) {
	if !validContainerName.MatchString(name) {
		return 0, false, errors.New("invalid container name")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://docker/containers/%s/json", name), nil)
	if err != nil {
		return 0, false, err
	}
	resp, err := dc.http.Do(req)
	if err != nil {
		return 0, false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
		return 0, false, fmt.Errorf("docker inspect %s HTTP %d: %s", name, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var parsed struct {
		State struct {
			Running bool `json:"Running"`
			Pid     int  `json:"Pid"`
		} `json:"State"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1024*1024)).Decode(&parsed); err != nil {
		return 0, false, err
	}
	return parsed.State.Pid, parsed.State.Running, nil
}

// InspectContainerPorts reads configured host port bindings and exposed ports even when stopped.
func (dc *DockerClient) InspectContainerPorts(ctx context.Context, name string) (ContainerInspectInfo, error) {
	if !validContainerName.MatchString(name) {
		return ContainerInspectInfo{}, errors.New("invalid container name")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://docker/containers/%s/json", name), nil)
	if err != nil {
		return ContainerInspectInfo{}, err
	}
	resp, err := dc.http.Do(req)
	if err != nil {
		return ContainerInspectInfo{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
		return ContainerInspectInfo{}, fmt.Errorf("docker inspect %s HTTP %d: %s", name, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var parsed struct {
		Name  string `json:"Name"`
		State struct {
			Running bool `json:"Running"`
		} `json:"State"`
		Config struct {
			Image        string              `json:"Image"`
			ExposedPorts map[string]struct{} `json:"ExposedPorts"`
		} `json:"Config"`
		HostConfig struct {
			NetworkMode  string `json:"NetworkMode"`
			PortBindings map[string][]struct {
				HostIP   string `json:"HostIp"`
				HostPort string `json:"HostPort"`
			} `json:"PortBindings"`
		} `json:"HostConfig"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2*1024*1024)).Decode(&parsed); err != nil {
		return ContainerInspectInfo{}, err
	}
	pubSeen := map[int]bool{}
	var pubPorts []int
	for k, bindings := range parsed.HostConfig.PortBindings {
		if strings.HasSuffix(strings.ToLower(k), "/udp") {
			continue
		}
		for _, b := range bindings {
			if p, err := strconv.Atoi(strings.TrimSpace(b.HostPort)); err == nil && p > 0 && !pubSeen[p] {
				pubSeen[p] = true
				pubPorts = append(pubPorts, p)
			}
		}
	}
	expSeen := map[int]bool{}
	var expPorts []int
	for k := range parsed.Config.ExposedPorts {
		if strings.HasSuffix(strings.ToLower(k), "/udp") {
			continue
		}
		portPart := strings.SplitN(k, "/", 2)[0]
		if p, err := strconv.Atoi(strings.TrimSpace(portPart)); err == nil && p > 0 && !expSeen[p] {
			expSeen[p] = true
			expPorts = append(expPorts, p)
		}
	}
	sort.Ints(pubPorts)
	sort.Ints(expPorts)
	cName := strings.TrimPrefix(parsed.Name, "/")
	if cName == "" {
		cName = name
	}
	return ContainerInspectInfo{
		Name:         cName,
		Image:        parsed.Config.Image,
		Running:      parsed.State.Running,
		NetworkMode:  parsed.HostConfig.NetworkMode,
		PublicPorts:  pubPorts,
		ExposedPorts: expPorts,
	}, nil
}

func (dc *DockerClient) ContainerAction(ctx context.Context, name, action string) error {
	if !validContainerName.MatchString(name) {
		return errors.New("invalid container name")
	}
	switch action {
	case "start", "stop", "restart":
	default:
		return errors.New("unsupported action")
	}
	url := fmt.Sprintf("http://docker/containers/%s/%s", name, action)
	if action == "stop" || action == "restart" {
		url += "?t=20"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, nil)
	if err != nil {
		return err
	}
	resp, err := dc.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == 204 || resp.StatusCode == 304 {
		return nil
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	return fmt.Errorf("docker %s %s failed (HTTP %d): %s", action, name, resp.StatusCode, strings.TrimSpace(string(body)))
}

type containerDetail struct {
	ID           string
	Name         string
	Running      bool
	HasHealth    bool
	HealthStatus string
	NetworkMode  string
}

func (dc *DockerClient) inspectContainerDetail(ctx context.Context, name string) (containerDetail, error) {
	if !validContainerName.MatchString(name) {
		return containerDetail{}, errors.New("invalid container name")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://docker/containers/%s/json", name), nil)
	if err != nil {
		return containerDetail{}, err
	}
	resp, err := dc.http.Do(req)
	if err != nil {
		return containerDetail{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
		return containerDetail{}, fmt.Errorf("docker inspect %s HTTP %d: %s", name, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var parsed struct {
		ID    string `json:"Id"`
		Name  string `json:"Name"`
		State struct {
			Running bool `json:"Running"`
			Health  *struct {
				Status string `json:"Status"`
			} `json:"Health"`
		} `json:"State"`
		HostConfig struct {
			NetworkMode string `json:"NetworkMode"`
		} `json:"HostConfig"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2*1024*1024)).Decode(&parsed); err != nil {
		return containerDetail{}, err
	}
	cleanName := strings.TrimPrefix(parsed.Name, "/")
	if cleanName == "" {
		cleanName = name
	}
	det := containerDetail{
		ID:          parsed.ID,
		Name:        cleanName,
		Running:     parsed.State.Running,
		NetworkMode: parsed.HostConfig.NetworkMode,
	}
	if parsed.State.Health != nil {
		det.HasHealth = true
		det.HealthStatus = strings.ToLower(strings.TrimSpace(parsed.State.Health.Status))
	}
	return det, nil
}

// FindNetNSDependents returns sorted names of running containers whose NetworkMode shares targetName's network namespace.
func (dc *DockerClient) FindNetNSDependents(ctx context.Context, targetName string) ([]string, error) {
	target, err := dc.inspectContainerDetail(ctx, targetName)
	if err != nil {
		return nil, err
	}
	all, err := dc.ListContainers(ctx)
	if err != nil {
		return nil, err
	}
	shortID := target.ID
	if len(shortID) > 12 {
		shortID = shortID[:12]
	}
	var deps []string
	for _, c := range all {
		if c.State != "running" || strings.EqualFold(c.Name, target.Name) || strings.EqualFold(c.Name, targetName) {
			continue
		}
		det, err := dc.inspectContainerDetail(ctx, c.Name)
		if err != nil {
			continue
		}
		nm := strings.TrimSpace(det.NetworkMode)
		if (target.ID != "" && nm == "container:"+target.ID) ||
			(shortID != "" && nm == "container:"+shortID) ||
			nm == "container:"+target.Name ||
			nm == "container:"+targetName {
			deps = append(deps, det.Name)
		}
	}
	sort.Slice(deps, func(i, j int) bool {
		return strings.ToLower(deps[i]) < strings.ToLower(deps[j])
	})
	return deps, nil
}

// WaitContainerReady polls until the container is running (and healthy if it defines a Docker healthcheck).
func (dc *DockerClient) WaitContainerReady(ctx context.Context, name string, maxWait time.Duration) error {
	if maxWait <= 0 {
		maxWait = 25 * time.Second
	}
	poll := dc.waitPollInterval
	if poll <= 0 {
		poll = 1 * time.Second
	}
	deadline := time.Now().Add(maxWait)
	for {
		det, err := dc.inspectContainerDetail(ctx, name)
		if err == nil && det.Running && (!det.HasHealth || det.HealthStatus == "healthy") {
			return nil
		}
		if time.Now().After(deadline) {
			if err != nil {
				return fmt.Errorf("timeout waiting for %s: %w", name, err)
			}
			return fmt.Errorf("timeout waiting for %s to become ready (running=%v health=%q)", name, det.Running, det.HealthStatus)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(poll):
		}
	}
}

// ContainerActionWithDependents runs ContainerAction and, for start/restart, restarts any running containers
// sharing the target's network namespace (e.g. network_mode: service:gluetun) once the target is ready.
func (dc *DockerClient) ContainerActionWithDependents(ctx context.Context, name, action string) ([]string, error) {
	if action != "restart" && action != "start" {
		return nil, dc.ContainerAction(ctx, name, action)
	}
	var deps []string
	if action == "restart" {
		deps, _ = dc.FindNetNSDependents(ctx, name)
	}
	if err := dc.ContainerAction(ctx, name, action); err != nil {
		return nil, err
	}
	if action == "start" {
		deps, _ = dc.FindNetNSDependents(ctx, name)
	}
	if len(deps) == 0 {
		return nil, nil
	}
	_ = dc.WaitContainerReady(ctx, name, 25*time.Second)
	var restarted []string
	var errs []error
	for _, dep := range deps {
		if err := dc.ContainerAction(ctx, dep, "restart"); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", dep, err))
			continue
		}
		restarted = append(restarted, dep)
	}
	return restarted, errors.Join(errs...)
}

func (dc *DockerClient) ExecSimple(ctx context.Context, container string, cmd []string) (string, error) {
	return dc.execInternal(ctx, container, cmd, false)
}

func (dc *DockerClient) ExecDetached(ctx context.Context, container string, cmd []string) error {
	_, err := dc.execInternal(ctx, container, cmd, true)
	return err
}

func (dc *DockerClient) execInternal(ctx context.Context, container string, cmd []string, detach bool) (string, error) {
	if !validContainerName.MatchString(container) {
		return "", errors.New("invalid container name")
	}
	payload, _ := json.Marshal(map[string]any{
		"AttachStdout": !detach,
		"AttachStderr": !detach,
		"Tty":          false,
		"Cmd":          cmd,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("http://docker/containers/%s/exec", container), bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := dc.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 201 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
		return "", fmt.Errorf("exec create HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	var created struct {
		ID string `json:"Id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		return "", err
	}

	startPayload, _ := json.Marshal(map[string]any{"Detach": detach, "Tty": false})
	req2, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("http://docker/exec/%s/start", created.ID), bytes.NewReader(startPayload))
	if err != nil {
		return "", err
	}
	req2.Header.Set("Content-Type", "application/json")
	resp2, err := dc.http.Do(req2)
	if err != nil {
		return "", err
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != 200 {
		b, _ := io.ReadAll(io.LimitReader(resp2.Body, 256))
		return "", fmt.Errorf("exec start HTTP %d: %s", resp2.StatusCode, strings.TrimSpace(string(b)))
	}
	if detach {
		return "", nil
	}
	raw, _ := io.ReadAll(io.LimitReader(resp2.Body, 64*1024))
	return demuxDockerStream(raw), nil
}

func demuxDockerStream(raw []byte) string {
	var out bytes.Buffer
	for len(raw) >= 8 {
		streamType := raw[0]
		if streamType != 1 && streamType != 2 {
			// Not multiplexed
			out.Write(raw)
			break
		}
		size := int(binary.BigEndian.Uint32(raw[4:8]))
		raw = raw[8:]
		if size > len(raw) {
			size = len(raw)
		}
		out.Write(raw[:size])
		raw = raw[size:]
	}
	if out.Len() == 0 && len(raw) > 0 {
		out.Write(raw)
	}
	return out.String()
}

// RunSSDFstrim trims ONLY the two SSD mounts (/ and proxshare-ssd). NEVER touches HDDs.
func RunSSDFstrim(ctx context.Context) ([]string, error) {
	targets := []string{
		"/",
		"/srv/dev-disk-by-uuid-11111111-1111-4111-8111-111111111111",
	}
	results := make([]string, 0, len(targets))
	for _, m := range targets {
		cctx, cancel := context.WithTimeout(ctx, 90*time.Second)
		out, err := exec.CommandContext(cctx, "/usr/sbin/fstrim", "-v", m).CombinedOutput()
		cancel()
		line := strings.TrimSpace(string(out))
		if err != nil {
			results = append(results, fmt.Sprintf("%s: error (%v) %s", m, err, line))
			continue
		}
		results = append(results, line)
	}
	return results, nil
}
