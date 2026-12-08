package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	strataRepo = "Niko1221/Strata"
	basaltRepo = "jesdga95/basalt"
)

func (a app) managedZip(id, url, hash string, size int64, required ...string) (string, error) {
	dest := a.path("engines", id)
	verify := func(root string) error {
		for _, name := range required {
			info, err := os.Stat(filepath.Join(root, name))
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() {
				return fmt.Errorf("invalid component %s", name)
			}
		}
		return nil
	}
	if err := verify(dest); err == nil {
		return dest, nil
	}
	if _, err := os.Stat(dest); !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("incomplete managed installation %s", dest)
	}
	cache := a.path("cache", "engines")
	if err := os.MkdirAll(cache, 0700); err != nil {
		return "", err
	}
	part := filepath.Join(cache, hash+".part")
	fmt.Println("Downloading", id)
	if err := (artifact{url, hash, size}).fetch(part); err != nil {
		return "", err
	}
	staging, err := os.MkdirTemp(a.path("engines"), ".external-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(staging)
	if err := extractZip(part, staging); err != nil {
		return "", err
	}
	root := staging
	if verify(root) != nil {
		entries, err := os.ReadDir(staging)
		if err != nil {
			return "", err
		}
		if len(entries) == 1 && entries[0].IsDir() {
			root = filepath.Join(root, entries[0].Name())
		}
	}
	if err := verify(root); err != nil {
		return "", fmt.Errorf("%s archive layout: %w", id, err)
	}
	if err := renameDirWithRetry(root, dest); err != nil {
		return "", err
	}
	if err := os.Remove(part); err != nil {
		warning(err.Error())
	}
	return dest, nil
}

func runPreparation(directory, exe string, env []string, args ...string) error {
	cmd := exec.Command(exe, args...)
	cmd.Dir = directory
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.Env = append(os.Environ(), env...)
	return cmd.Run()
}

func (a app) guidedStrata(m *menu) error {
	if err := a.requireStopped(); err != nil {
		return err
	}
	s, err := a.settings()
	if err != nil {
		return err
	}
	entries := []string{tr("Prepare a model with Strata", "用 Strata 准备模型"), tr("Use a registered model or an existing profile", "使用已登记模型或已有配置")}
	canReuse := s.Strata != nil && s.Strata.validate() == nil
	if canReuse {
		entries = append([]string{tr("Reuse the configured Strata model", "沿用已配置的 Strata 模型")}, entries...)
	}
	choice, err := m.choose("Strata", entries, 0)
	if err != nil {
		return err
	}
	if canReuse {
		if choice == 0 {
			return a.setupStrata(s.Strata.Directory, s.Strata.Profile)
		}
		choice--
	}
	var profile string
	if choice == 1 {
		profile, err = m.required(tr("Strata alias or absolute JSON profile path: ", "输入 Strata 别名或 JSON 配置绝对路径: "))
		if err != nil {
			return err
		}
		profile = strings.Trim(profile, "\"")
		if _, err := a.resolveEngineModel(profile, strataEngine); err != nil {
			return err
		}
	}
	dir, err := a.installStrata()
	if err != nil {
		return err
	}
	if choice == 0 {
		fmt.Println(tr("Choose the model in the Strata installer. Model downloads can be large.", "请在 Strata 安装界面选择模型。模型下载可能占用较大空间。"))
		if err := runPreparation(dir, filepath.Join(dir, "python", "python.exe"), []string{"STRATA_INSTALL_DIR=" + dir, "PYTHONUTF8=1", "PYTHONNOUSERSITE=1", "PYTHONHOME=", "PYTHONPATH="},
			filepath.Join(dir, "setup.py"), "--setup", "--no-start", "--data-dir", a.path("models", "strata")); err != nil {
			return fmt.Errorf("Strata model preparation: %w", err)
		}
		profiles, err := filepath.Glob(filepath.Join(dir, "strata-*.json"))
		if err != nil {
			return err
		}
		if len(profiles) == 0 {
			return fmt.Errorf("no prepared Strata model profile found in %s", dir)
		}
		if len(profiles) == 1 {
			profile = profiles[0]
		} else {
			labels := make([]string, len(profiles))
			for i, p := range profiles {
				labels[i] = filepath.Base(p)
			}
			i, err := m.choose(tr("Select the prepared profile", "选择已准备好的模型配置"), labels, -1)
			if err != nil {
				return err
			}
			profile = profiles[i]
		}
	}
	return a.setupStrata(dir, profile)
}

func (a app) guidedBasalt(m *menu) error {
	if err := a.requireStopped(); err != nil {
		return err
	}
	if _, err := basaltGPU(); err != nil {
		return err
	}
	s, err := a.settings()
	if err != nil {
		return err
	}
	options := []string{tr("Download Qwen4-35B-A3B (show size before downloading)", "下载 Qwen4-35B-A3B（下载前显示大小）"), tr("Use a registered Basalt alias or pack", "使用已登记的 Basalt 别名或已有模型包")}
	canReuse := s.Basalt != nil && s.Basalt.validate() == nil
	if canReuse {
		options = append([]string{tr("Reuse the configured Basalt model", "沿用已配置的 Basalt 模型")}, options...)
	}
	choice, err := m.choose("Basalt", options, 0)
	if err != nil {
		return err
	}
	if canReuse {
		if choice == 0 {
			return a.setupBasaltWithPython(s.Basalt.Executable, s.Basalt.Model, s.Basalt.Python)
		}
		choice--
	}
	const repo = "jesdga/Qwen4-35B-A3B-Basalt"
	const file = "Qwen4-35B-A3B-NVFP4.basalt"
	const alias = "qwen4-35b-basalt"
	model := alias
	downloadModel := false
	if choice == 1 {
		model, err = m.required(tr("Basalt alias or absolute .basalt path: ", "输入 Basalt 别名或 .basalt 文件绝对路径: "))
		if err != nil {
			return err
		}
		model = strings.Trim(model, "\"")
		if _, err := a.resolveEngineModel(model, basaltEngine); err != nil {
			return err
		}
	} else {
		path, err := a.resolveEngineModel(alias, basaltEngine)
		if err != nil || checkExternalModel(path, basaltEngine) != nil {
			art, err := hubArtifact(repo, file)
			if err != nil {
				return err
			}
			label := fmt.Sprintf(tr("Download %.1f GiB", "下载 %.1f GiB"), float64(art.Size)/(1<<30))
			if _, err := m.choose(file, []string{label}, -1); err != nil {
				return err
			}
			downloadModel = true
		}
	}
	dir, err := a.managedZip("basalt-0.7.1", "https://github.com/jesdga95/basalt/releases/download/v0.7.1/basalt-v0.7.1-windows-x64.zip",
		"bc39b60e2929ca274f693b7c7a76e988698a052a37c36f90765d9bac1aebe65c", 113947537, "bin/basalt.exe", "requirements.txt")
	if err != nil {
		return err
	}
	tools, err := a.managedZip("uv-0.13.13", "https://github.com/astral-sh/uv/releases/download/0.13.13/uv-x86_64-pc-windows-msvc.zip",
		"b656d0fee47bfac6d2656743c74131b248aaadcfa7359fa0b0c05b07d8ed576a", 15732878, "uv.exe")
	if err != nil {
		return err
	}
	python, err := a.ensureBasaltPython(dir, tools)
	if err != nil {
		return err
	}
	if downloadModel {
		if err := a.changeModel("install", []string{repo, file, alias}); err != nil {
			return err
		}
	}
	return a.setupBasaltWithPython(filepath.Join(dir, "bin", "basalt.exe"), model, python)
}

func (a app) ensureBasaltPython(dir, tools string) (string, error) {
	venv := filepath.Join(dir, "python-env")
	python := filepath.Join(venv, "Scripts", "python.exe")
	ready := filepath.Join(venv, ".llamactl-ready")
	if _, err := os.Stat(ready); err == nil {
		return python, nil
	}
	uv := filepath.Join(tools, "uv.exe")
	env := []string{"UV_PYTHON_INSTALL_DIR=" + filepath.Join(dir, "python-runtime"), "UV_CACHE_DIR=" + a.path("cache", "basalt-python")}
	if err := runPreparation(dir, uv, env, "venv", "--allow-existing", "--python", "3.13", "--managed-python", venv); err != nil {
		return "", err
	}
	if err := runPreparation(dir, uv, env, "pip", "install", "--python", python, "-r", filepath.Join(dir, "requirements.txt")); err != nil {
		return "", err
	}
	if err := os.WriteFile(ready, []byte("ok\n"), 0600); err != nil {
		return "", err
	}
	return python, nil
}

func fetchExternalRelease(repo, tag string) (release, error) {
	var r release
	if tag != "" {
		if !versionName.MatchString(tag) {
			return r, errors.New("invalid release tag")
		}
		err := getJSON("https://api.github.com/repos/"+repo+"/releases/tags/"+tag, &r)
		return r, err
	}
	err := getJSON("https://api.github.com/repos/"+repo+"/releases/latest", &r)
	return r, err
}

func findExternalAsset(r release, prefix, suffix string) (releaseAsset, string, error) {
	for _, asset := range r.Assets {
		if strings.HasPrefix(asset.Name, prefix) && strings.HasSuffix(asset.Name, suffix) {
			hash, ok := strings.CutPrefix(asset.Digest, "sha256:")
			if !ok {
				return releaseAsset{}, "", fmt.Errorf("release asset %s has no SHA-256", asset.Name)
			}
			if !(artifact{asset.URL, hash, asset.Size}).valid() {
				return releaseAsset{}, "", fmt.Errorf("invalid release metadata for %s", asset.Name)
			}
			return asset, hash, nil
		}
	}
	return releaseAsset{}, "", fmt.Errorf("no matching Windows x64 package in release %s", r.Tag)
}

func (a app) updateStrata(tag string) error {
	if runtime.GOOS != "windows" || runtime.GOARCH != "amd64" {
		return errors.New("experimental Strata support requires Windows x64")
	}
	s, err := a.settings()
	if err != nil {
		return err
	}
	if s.Strata == nil {
		return errors.New("run setup --engine strata first")
	}
	r, err := fetchExternalRelease(strataRepo, tag)
	if err != nil {
		return err
	}
	asset, hash, err := findExternalAsset(r, "strata-control-", "-windows-x86_64.zip")
	if err != nil {
		return err
	}
	id := "strata-" + strings.TrimPrefix(r.Tag, "v")
	if !versionName.MatchString(id) {
		return errors.New("invalid engine ID")
	}
	dir, err := a.managedZip(id, asset.URL, hash, asset.Size, "strata.py", "setup.py", "python/python.exe")
	if err != nil {
		return err
	}
	if err := a.setupStrata(dir, s.Strata.Profile); err != nil {
		return err
	}
	success("Updated Strata to " + r.Tag + " (restart a running Router to use it)")
	return nil
}

func (a app) updateBasalt(tag string) error {
	if runtime.GOOS != "windows" || runtime.GOARCH != "amd64" {
		return errors.New("experimental Basalt support requires Windows x64")
	}
	s, err := a.settings()
	if err != nil {
		return err
	}
	if s.Basalt == nil {
		return errors.New("run setup --engine basalt first")
	}
	if _, err := basaltGPU(); err != nil {
		return err
	}
	r, err := fetchExternalRelease(basaltRepo, tag)
	if err != nil {
		return err
	}
	asset, hash, err := findExternalAsset(r, "basalt-", "-windows-x64.zip")
	if err != nil {
		return err
	}
	id := "basalt-" + strings.TrimPrefix(r.Tag, "v")
	if !versionName.MatchString(id) {
		return errors.New("invalid engine ID")
	}
	dir, err := a.managedZip(id, asset.URL, hash, asset.Size, "bin/basalt.exe", "requirements.txt")
	if err != nil {
		return err
	}
	tools, err := a.managedZip("uv-0.13.13", "https://github.com/astral-sh/uv/releases/download/0.13.13/uv-x86_64-pc-windows-msvc.zip",
		"b656d0fee47bfac6d2656743c74131b248aaadcfa7359fa0b0c05b07d8ed576a", 15732878, "uv.exe")
	if err != nil {
		return err
	}
	python, err := a.ensureBasaltPython(dir, tools)
	if err != nil {
		return err
	}
	if err := a.setupBasaltWithPython(filepath.Join(dir, "bin", "basalt.exe"), s.Basalt.Model, python); err != nil {
		return err
	}
	success("Updated Basalt to " + r.Tag + " (restart a running Router to use it)")
	return nil
}

func (a app) installStrata() (string, error) {
	return a.managedZip("strata-0.2.29",
		"https://github.com/Niko1221/Strata/releases/download/v0.2.29/strata-control-0.1.77-windows-x86_64.zip",
		"3326137c8e8a575a9fba5e82ba214d36337b2c662e208d807297f619120aab12", 63651130, "strata.py", "setup.py", "python/python.exe")
}
