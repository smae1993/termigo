package workspace

import (
	"context"
	"errors"
	"fmt"
	"path"
	"regexp"
	"strings"
	"time"
)

var dockerName = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,254}$")
var imageReference = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9_./:@-]{0,511}$")
var imageID = regexp.MustCompile("^sha256:[a-f0-9]{64}$")
var registryHost = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9.-]{0,252}(:[0-9]{1,5})?$")

func dockerResourceCommand(kind, action, target string) (string, error) {
	switch kind {
	case "images":
		switch action {
		case "pull":
			if imageReference.MatchString(target) {
				return "docker image pull " + quote(target), nil
			}
		case "remove":
			if imageID.MatchString(target) || imageReference.MatchString(target) {
				return "docker image rm " + quote(target), nil
			}
		}
	case "networks":
		if dockerName.MatchString(target) {
			switch action {
			case "create":
				return "docker network create --driver bridge " + quote(target), nil
			case "remove":
				return "docker network rm " + quote(target), nil
			}
		}
	case "volumes":
		if dockerName.MatchString(target) {
			switch action {
			case "create":
				return "docker volume create " + quote(target), nil
			case "remove":
				return "docker volume rm " + quote(target), nil
			}
		}
	}
	return "", errors.New("unsupported Docker resource operation or invalid target")
}

func (s *Service) DockerResourceAction(id, secret, kind, action, target string) (string, error) {
	cmd, err := dockerResourceCommand(kind, action, target)
	if err != nil {
		return "", err
	}
	timeout := 45 * time.Second
	dedicated := action == "pull" || action == "remove"
	if action == "pull" {
		timeout = 15 * time.Minute
	}
	_, ctx, finish, err := s.ops.begin(context.Background(), id, kind, target, action, action == "remove")
	if err != nil {
		return "", err
	}
	out, err := s.runWithContext(ctx, id, secret, cmd+" 2>&1", timeout, dedicated)
	finish(err, action+" "+target)
	return out, err
}

func (s *Service) ContainerDetails(id, secret, target string) (string, error) {
	if !containerID.MatchString(target) {
		return "", errors.New("invalid container ID")
	}
	// Deliberately omit environment variables and raw inspect output.
	format := "Name: {{.Name}}\nImage: {{.Config.Image}}\nState: {{.State.Status}}\nRestart policy: {{.HostConfig.RestartPolicy.Name}}\nPorts: {{json .NetworkSettings.Ports}}\nNetworks: {{range $k, $v := .NetworkSettings.Networks}}{{$k}} {{end}}\nMounts: {{range .Mounts}}{{.Type}}: {{.Source}} -> {{.Destination}}; {{end}}"
	return s.run(id, secret, "docker inspect --format "+quote(format)+" "+target)
}

func validateRegistryAuth(registry, username string) error {
	if registry != "" && !registryHost.MatchString(registry) {
		return errors.New("invalid registry hostname")
	}
	if strings.TrimSpace(username) == "" || len(username) > 256 || strings.ContainsAny(username, "\x00\r\n") {
		return errors.New("invalid registry username")
	}
	return nil
}

func (s *Service) DockerLogin(id, secret, registry, username, registryPassword string) (string, error) {
	registry = strings.TrimSpace(registry)
	if err := validateRegistryAuth(registry, username); err != nil {
		return "", err
	}
	if registryPassword == "" || len(registryPassword) > 16384 {
		return "", errors.New("invalid or empty registry password/token")
	}
	cmd := "docker login --username " + quote(username) + " --password-stdin"
	if registry != "" {
		cmd += " " + quote(registry)
	}
	// Send registry credentials solely on stdin so they never appear in argv or shell history.
	return s.runWithStdin(context.Background(), id, secret, cmd+" 2>&1", []byte(registryPassword+"\n"), 45*time.Second)
}

func (s *Service) DockerLogout(id, secret, registry string) (string, error) {
	registry = strings.TrimSpace(registry)
	if registry != "" && !registryHost.MatchString(registry) {
		return "", errors.New("invalid registry hostname")
	}
	cmd := "docker logout"
	if registry != "" {
		cmd += " " + quote(registry)
	}
	return s.run(id, secret, cmd+" 2>&1")
}

func validateVolumeBackupArgs(volumeName, archivePath, helperImage string) (string, string, error) {
	if !dockerName.MatchString(volumeName) {
		return "", "", errors.New("invalid volume name")
	}
	cleaned, err := remotePath(archivePath)
	if err != nil {
		return "", "", err
	}
	if !strings.HasSuffix(strings.ToLower(cleaned), ".tar.gz") {
		return "", "", errors.New("archive path must end with .tar.gz")
	}
	if strings.Contains(cleaned, ",") {
		return "", "", errors.New("archive path cannot contain commas")
	}
	img := strings.TrimSpace(helperImage)
	if img == "" {
		return "", "", errors.New("specify a locally present helper image containing tar (e.g. alpine:3.21)")
	}
	if !imageReference.MatchString(img) && !imageID.MatchString(img) {
		return "", "", errors.New("invalid helper image reference")
	}
	return cleaned, img, nil
}

func (s *Service) BackupVolume(id, secret, volumeName, archivePath, helperImage string) (string, error) {
	cleaned, img, err := validateVolumeBackupArgs(volumeName, archivePath, helperImage)
	if err != nil {
		return "", err
	}
	dir := path.Dir(cleaned)
	base := path.Base(cleaned)
	// Require helper image already present locally (no implicit pull), verify volume exists,
	// never overwrite archive, create with umask 077, and chown output to the SSH user.
	cmd := strings.Join([]string{
		"docker volume inspect " + quote(volumeName) + " >/dev/null",
		"docker image inspect " + quote(img) + " >/dev/null",
		"test ! -e " + quote(cleaned),
		fmt.Sprintf(
			"docker run --rm --mount %s --mount %s %s sh -c %s _ %s \"$(id -u)\" \"$(id -g)\"",
			quote("type=volume,source="+volumeName+",target=/src,readonly"),
			quote("type=bind,source="+dir+",target=/backup"),
			quote(img),
			quote(`umask 077 && tar -czf "$1" -C /src . && chown "$2:$3" "$1"`),
			quote("/backup/"+base),
		),
		"ls -lh -- " + quote(cleaned),
	}, " && ")

	_, ctx, finish, err := s.ops.begin(context.Background(), id, "volume-backup", volumeName, "backup", false)
	if err != nil {
		return "", err
	}
	out, err := s.runWithContext(ctx, id, secret, cmd+" 2>&1", 15*time.Minute, true)
	finish(err, "Backup created: "+cleaned)
	return out, err
}

func (s *Service) RestoreVolume(id, secret, volumeName, confirmVolume, archivePath, helperImage string) (string, error) {
	cleaned, img, err := validateVolumeBackupArgs(volumeName, archivePath, helperImage)
	if err != nil {
		return "", err
	}
	if confirmVolume != volumeName {
		return "", errors.New("confirmation name must exactly match the target volume")
	}
	dir := path.Dir(cleaned)
	base := path.Base(cleaned)
	// Require existing volume, existing archive, and locally present helper image before extracting.
	cmd := strings.Join([]string{
		"docker volume inspect " + quote(volumeName) + " >/dev/null",
		"docker image inspect " + quote(img) + " >/dev/null",
		"test -f " + quote(cleaned),
		fmt.Sprintf(
			"docker run --rm --mount %s --mount %s %s tar -xzf %s -C /dst",
			quote("type=volume,source="+volumeName+",target=/dst"),
			quote("type=bind,source="+dir+",target=/backup,readonly"),
			quote(img),
			quote("/backup/"+base),
		),
	}, " && ")

	_, ctx, finish, err := s.ops.begin(context.Background(), id, "volume-restore", volumeName, "restore", true)
	if err != nil {
		return "", err
	}
	out, err := s.runWithContext(ctx, id, secret, cmd+" 2>&1", 15*time.Minute, true)
	finish(err, "Restored "+volumeName+" from "+cleaned)
	return out, err
}
