package workspace

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/pkg/sftp"
)

var envVarKey = regexp.MustCompile("^[A-Za-z_][A-Za-z0-9_]*$")

type ComposeSpec struct {
	Name      string   `json:"name"`
	Directory string   `json:"directory"`
	Files     []string `json:"files"`
}

func composePrefix(spec ComposeSpec) (string, error) {
	if !projectName.MatchString(spec.Name) {
		return "", errors.New("invalid Compose project name")
	}
	dir, err := remotePath(spec.Directory)
	if err != nil {
		return "", err
	}
	if len(spec.Files) < 1 || len(spec.Files) > 8 {
		return "", errors.New("one to eight Compose files required")
	}
	cmd := "cd " + quote(dir) + " && docker compose --project-directory " + quote(dir) + " --project-name " + quote(spec.Name)
	seen := map[string]bool{}
	for _, p := range spec.Files {
		p, err = remotePath(p)
		if err != nil {
			return "", err
		}
		if seen[p] {
			return "", errors.New("duplicate Compose file")
		}
		seen[p] = true
		cmd += " --file " + quote(p)
	}
	return cmd, nil
}

func composeOperation(spec ComposeSpec, op string) (string, error) {
	prefix, err := composePrefix(spec)
	if err != nil {
		return "", err
	}
	switch op {
	case "validate":
		return prefix + " config --quiet", nil
	case "services":
		return prefix + " config --services", nil
	case "pull":
		return prefix + " pull", nil
	case "build":
		return prefix + " build", nil
	case "deploy":
		return prefix + " up -d", nil
	case "recreate":
		return prefix + " up -d --force-recreate", nil
	case "logs":
		return prefix + " logs --no-color --tail 200", nil
	default:
		return "", errors.New("unsupported Compose operation")
	}
}

func (s *Service) composeWorkingDir(ctx context.Context, id, secret, name string) (string, error) {
	containers, err := s.ProjectContainers(id, secret, name)
	if err != nil {
		return "", err
	}
	if len(containers) == 0 {
		return "", errors.New("project has no containers to verify working directory")
	}
	ids := make([]string, 0, len(containers))
	for _, c := range containers {
		if !containerID.MatchString(c.ID) {
			return "", errors.New("invalid discovered container ID")
		}
		ids = append(ids, c.ID)
	}
	raw, err := s.runWithContext(
		ctx, id, secret,
		"docker inspect --format "+quote(`{{ index .Config.Labels "com.docker.compose.project.working_dir" }}`)+" "+strings.Join(ids, " "),
		45*time.Second, false,
	)
	if err != nil {
		return "", err
	}
	dir := ""
	for _, line := range strings.Split(strings.TrimSpace(raw), "\n") {
		current := strings.TrimSpace(line)
		if _, err := remotePath(current); err != nil {
			return "", errors.New("compose working directory unavailable")
		}
		if dir != "" && current != dir {
			return "", errors.New("inconsistent Compose project directories")
		}
		dir = current
	}
	if dir == "" {
		return "", errors.New("compose working directory unavailable")
	}
	return dir, nil
}

func (s *Service) ComposeOperation(id, secret string, spec ComposeSpec, op string) (string, error) {
	cmd, err := composeOperation(spec, op)
	if err != nil {
		return "", err
	}
	mutating := op == "pull" || op == "build" || op == "deploy" || op == "recreate"
	timeout := 45 * time.Second
	if mutating {
		timeout = 15 * time.Minute
	}

	_, ctx, finish, err := s.ops.begin(context.Background(), id, "compose", spec.Name, op, mutating)
	if err != nil {
		return "", err
	}

	var opErr error
	defer func() {
		finish(opErr, "Completed: "+op)
	}()

	if mutating {
		validate, err := composeOperation(spec, "validate")
		if err != nil {
			opErr = err
			return "", err
		}
		if _, err = s.runWithContext(ctx, id, secret, validate, 45*time.Second, false); err != nil {
			opErr = fmt.Errorf("validation: %w", err)
			return "", opErr
		}
	}
	out, err := s.runWithContext(ctx, id, secret, cmd+" 2>&1", timeout, mutating)
	opErr = err
	return out, err
}

func (s *Service) DiscoveredComposeSpec(id, secret, name string) (ComposeSpec, error) {
	if !projectName.MatchString(name) {
		return ComposeSpec{}, errors.New("invalid project name")
	}
	projects, err := s.Projects(id, secret)
	if err != nil {
		return ComposeSpec{}, err
	}
	var spec ComposeSpec
	for _, p := range projects {
		if p.Name == name {
			spec.Name = p.Name
			for _, file := range strings.Split(p.ConfigFiles, ",") {
				f := strings.TrimSpace(file)
				if f != "" {
					spec.Files = append(spec.Files, f)
				}
			}
			break
		}
	}
	if spec.Name == "" {
		return spec, errors.New("project not found")
	}
	dir, err := s.composeWorkingDir(context.Background(), id, secret, name)
	if err != nil {
		return spec, err
	}
	spec.Directory = dir
	_, err = composePrefix(spec)
	return spec, err
}

func isEnvFilePath(p string) bool {
	base := strings.ToLower(path.Base(p))
	return base == ".env" || strings.HasPrefix(base, ".env.") || strings.HasSuffix(base, ".env")
}

func validateEnvContent(text string) error {
	if len(text) == 0 || len(text) > maxEditBytes || !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
		return errors.New("invalid environment file content")
	}
	for i, rawLine := range strings.Split(text, "\n") {
		line := strings.TrimRight(rawLine, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		key, _, ok := strings.Cut(trimmed, "=")
		if !ok || !envVarKey.MatchString(strings.TrimSpace(key)) {
			// Do not echo the line value because .env files contain secrets.
			return fmt.Errorf("invalid environment entry on line %d (expected KEY=value)", i+1)
		}
	}
	return nil
}

func (s *Service) createExclusiveRemoteText(id, secret, p, text string) (string, error) {
	err := s.withSFTP(id, secret, 45*time.Second, func(fs *sftp.Client) error {
		f, e := fs.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL)
		if e != nil {
			return e
		}
		if e = fs.Chmod(p, 0600); e == nil {
			var n int
			n, e = io.WriteString(f, text)
			if e == nil && n != len(text) {
				e = io.ErrShortWrite
			}
		}
		closeErr := f.Close()
		if e == nil {
			e = closeErr
		}
		if e != nil {
			if cleanup := fs.Remove(p); cleanup != nil {
				return fmt.Errorf("%w; partial file may remain: %v", e, cleanup)
			}
		}
		return e
	})
	if err != nil {
		return "", err
	}
	return digest([]byte(text)), nil
}

func (s *Service) CreateComposeFile(id, secret, p, text string) (string, error) {
	p, err := remotePath(p)
	if err != nil {
		return "", err
	}
	ext := strings.ToLower(path.Ext(p))
	if ext != ".yml" && ext != ".yaml" {
		return "", errors.New("YAML file required (.yml or .yaml)")
	}
	if len(text) == 0 || len(text) > maxEditBytes || !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
		return "", errors.New("invalid Compose document")
	}
	return s.createExclusiveRemoteText(id, secret, p, text)
}

func (s *Service) CreateEnvFile(id, secret, p, text string) (string, error) {
	p, err := remotePath(p)
	if err != nil {
		return "", err
	}
	if !isEnvFilePath(p) {
		return "", errors.New("environment filename must be .env, .env.*, or *.env")
	}
	if err := validateEnvContent(text); err != nil {
		return "", err
	}
	return s.createExclusiveRemoteText(id, secret, p, text)
}
