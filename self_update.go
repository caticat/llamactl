package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

func releaseVersion(value string) ([3]uint64, error) {
	var version [3]uint64
	parts := strings.Split(strings.TrimPrefix(value, "v"), ".")
	if len(parts) != 3 {
		return version, fmt.Errorf("unsupported release version %q", value)
	}
	for i, part := range parts {
		number, err := strconv.ParseUint(part, 10, 64)
		if err != nil {
			return version, fmt.Errorf("unsupported release version %q", value)
		}
		version[i] = number
	}
	return version, nil
}

func cliPackageName(tag, goos, goarch string) (string, error) {
	switch {
	case goos == "windows" && goarch == "amd64":
		return "llamactl-" + tag + "-windows-x64.zip", nil
	case goos == "linux" && goarch == "amd64":
		return "llamactl-" + tag + "-ubuntu-x64.tar.gz", nil
	case goos == "darwin" && goarch == "arm64":
		return "llamactl-" + tag + "-macos-arm64.tar.gz", nil
	case goos == "darwin" && goarch == "amd64":
		return "llamactl-" + tag + "-macos-x64.tar.gz", nil
	default:
		return "", fmt.Errorf("self-update is not supported on %s/%s", goos, goarch)
	}
}

func (a app) selfUpdate(exe string) error {
	if _, err := cliPackageName("v0.0.0", runtime.GOOS, runtime.GOARCH); err != nil {
		return err
	}
	if err := a.requireStopped(); err != nil {
		return err
	}
	var latest release
	if err := getJSON("https://api.github.com/repos/caticat/llamactl/releases/latest", &latest); err != nil {
		return err
	}
	current, err := releaseVersion(version)
	if err != nil {
		return err
	}
	target, err := releaseVersion(latest.Tag)
	if err != nil {
		return err
	}
	for i, n := range target {
		if n > current[i] {
			return a.installCLI(exe, latest)
		}
		if n < current[i] {
			break
		}
	}
	fmt.Println("llamactl is up to date:", version)
	return nil
}

func (a app) installCLI(exe string, latest release) error {
	name, err := cliPackageName(latest.Tag, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return err
	}
	for _, asset := range latest.Assets {
		if asset.Name != name {
			continue
		}
		hash, ok := strings.CutPrefix(asset.Digest, "sha256:")
		if !ok {
			return errors.New("release archive has no SHA-256")
		}
		artifact := artifact{asset.URL, hash, asset.Size}
		if !artifact.valid() {
			return errors.New("release archive metadata is invalid")
		}
		part := a.path("cache", "llamactl-"+hash+".part")
		fmt.Println("Downloading", name)
		if err := artifact.fetch(part); err != nil {
			return err
		}
		staging, err := os.MkdirTemp(filepath.Dir(exe), ".llamactl-update-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(staging)
		if err := extractArchive(part, name, staging); err != nil {
			return err
		}
		replacement := filepath.Join(staging, "llamactl", toolName("llamactl"))
		output, err := readTool(replacement, "version")
		line, _, _ := strings.Cut(output, "\n")
		fields := strings.Fields(line)
		if err != nil || len(fields) != 2 || fields[0] != "llamactl" || fields[1] != strings.TrimPrefix(latest.Tag, "v") {
			return fmt.Errorf("downloaded executable did not report release %s", latest.Tag)
		}
		backup := exe + ".previous"
		if err := replaceFile(exe, backup); err != nil {
			return fmt.Errorf("could not save previous executable: %w", err)
		}
		if err := replaceFile(replacement, exe); err != nil {
			return errors.Join(err, replaceFile(backup, exe))
		}
		if err := os.Remove(part); err != nil {
			warning(err.Error())
		}
		success("Updated llamactl to " + latest.Tag + ". Run it again to use the new version.")
		fmt.Println("Previous executable:", backup)
		return nil
	}
	return fmt.Errorf("release %s has no package for %s/%s", latest.Tag, runtime.GOOS, runtime.GOARCH)
}
