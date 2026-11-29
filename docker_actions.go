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
	"strings"
	"time"
)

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
	ID        string `json:"id"`
	Name      string `json:"name"`
	Label     string `json:"label"`
	Image     string `json:"image"`
	State     string `json:"state"`
	Status    string `json:"status"`
	Project   string `json:"project"`
	Protected bool   `json:"protected"`
	OnDemand  bool   `json:"on_demand"`
}

type DockerClient struct {
	http *http.Client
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
		out = append(out, ContainerSummary{
			ID:        shortID,
			Name:      name,
			Label:     label,
			Image:     c.Image,
			State:     c.State,
			Status:    c.Status,
			Project:   c.Labels["com.docker.compose.project"],
			Protected: protectedContainers[name],
			OnDemand:  isOD,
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
