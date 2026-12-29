package workspace

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

type Container struct {
	ID     string
	Names  string
	Image  string
	State  string
	Status string
	Ports  string
}

type Project struct {
	Name        string
	Status      string
	ConfigFiles string
}

var containerID = regexp.MustCompile("^[a-f0-9]{12,64}$")
var projectName = regexp.MustCompile("^[a-z0-9][a-z0-9_-]{0,127}$")

func decodeRows[T any](raw string) ([]T, error) {
	rows := []T{}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return rows, nil
	}
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal([]byte(trimmed), &rows); err != nil {
			return nil, err
		}
		return rows, nil
	}
	scanner := bufio.NewScanner(strings.NewReader(raw))
	scanner.Buffer(make([]byte, 4096), 4*1024*1024)
	for scanner.Scan() {
		if strings.TrimSpace(scanner.Text()) == "" {
			continue
		}
		var row T
		if err := json.Unmarshal(scanner.Bytes(), &row); err != nil {
			return nil, err
		}
		rows = append(rows, row)
	}
	return rows, scanner.Err()
}

func (s *Service) Containers(id, password string) ([]Container, error) {
	raw, err := s.run(id, password, "docker ps -a --no-trunc --format json")
	if err != nil {
		return nil, err
	}
	return decodeRows[Container](raw)
}

func (s *Service) ContainerAction(id, password, target, action string) error {
	if !containerID.MatchString(target) {
		return errors.New("invalid container ID")
	}
	switch action {
	case "start", "stop", "restart", "pause", "unpause", "rm":
	default:
		return errors.New("unsupported container action")
	}
	_, ctx, finish, err := s.ops.begin(context.Background(), id, "container", target, action, action == "stop" || action == "restart" || action == "rm" || action == "pause")
	if err != nil {
		return err
	}
	_, runErr := s.runWithContext(ctx, id, password, "docker container "+action+" "+target, 45*time.Second, true)
	finish(runErr, action+" "+target[:min(12, len(target))])
	return runErr
}

func (s *Service) ContainerLogs(id, password, target string) (string, error) {
	return s.ContainerLogsTail(id, password, target, 200)
}

func (s *Service) ContainerLogsTail(id, password, target string, tail int) (string, error) {
	if !containerID.MatchString(target) {
		return "", errors.New("invalid container ID")
	}
	if tail < 1 {
		tail = 200
	}
	if tail > 2000 {
		tail = 2000
	}
	return s.run(id, password, fmt.Sprintf("docker logs --tail %d %s 2>&1", tail, target))
}

func (s *Service) Projects(id, password string) ([]Project, error) {
	raw, err := s.run(id, password, "docker compose ls --all --format json")
	if err != nil {
		return nil, err
	}
	return decodeRows[Project](raw)
}

func quote(v string) string {
	return "'" + strings.ReplaceAll(v, "'", "'\\''") + "'"
}

func composeCommand(p Project, action string) (string, error) {
	if !projectName.MatchString(p.Name) {
		return "", errors.New("invalid project name")
	}
	switch action {
	case "start", "stop", "restart":
	default:
		return "", errors.New("unsupported compose action")
	}
	if strings.TrimSpace(p.ConfigFiles) == "" {
		return "", errors.New("compose files unavailable")
	}
	cmd := "docker compose --project-name " + quote(p.Name)
	for _, f := range strings.Split(p.ConfigFiles, ",") {
		f = strings.TrimSpace(f)
		cleaned, err := remotePath(f)
		if err != nil {
			return "", errors.New("absolute compose file path required")
		}
		cmd += " --file " + quote(cleaned)
	}
	return cmd + " " + action, nil
}

func (s *Service) ProjectAction(id, password, name, action string) error {
	if !projectName.MatchString(name) {
		return errors.New("invalid project name")
	}
	_, ctx, finish, err := s.ops.begin(context.Background(), id, "compose", name, action, action == "stop" || action == "restart")
	if err != nil {
		return err
	}
	var opErr error
	defer func() {
		finish(opErr, action+" "+name)
	}()

	projects, err := s.Projects(id, password)
	if err != nil {
		opErr = err
		return err
	}
	for _, p := range projects {
		if p.Name == name {
			cmd, err := composeCommand(p, action)
			if err != nil {
				opErr = err
				return err
			}
			dir, err := s.composeWorkingDir(ctx, id, password, name)
			if err != nil {
				opErr = err
				return err
			}
			_, opErr = s.runWithContext(ctx, id, password, "cd "+quote(dir)+" && "+cmd, 2*time.Minute, true)
			return opErr
		}
	}
	opErr = fmt.Errorf("compose project not found: %s", name)
	return opErr
}
