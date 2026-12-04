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

func (a app) selfUpdate(exe string) error {
	if runtime.GOARCH != "amd64" {
		return errors.New("self-update requires Windows x64")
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
	name := "llamactl-" + latest.Tag + "-windows-x64.zip"
	for _, asset := range latest.Assets {
		if asset.Name != name {
			continue
		}
		hash, ok := strings.CutPrefix(asset.Digest, "sha256:")
		if !ok {
			return errors.New("release zip has no SHA-256")
		}
		artifact := artifact{asset.URL, hash, asset.Size}
		if !artifact.valid() {
			return errors.New("release zip metadata is invalid")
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
		if err := extractZip(part, staging); err != nil {
			return err
		}
		replacement := filepath.Join(staging, "llamactl", "llamactl.exe")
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
	return fmt.Errorf("release %s has no Windows x64 package", latest.Tag)
}
