package main

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const hf = "https://huggingface.co"

var aliasPattern = regexp.MustCompile("^[a-z0-9][a-z0-9_-]{0,79}$")
var repoPattern = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9_.-]*/[a-zA-Z0-9][a-zA-Z0-9_.-]*$")
var shardPattern = regexp.MustCompile("(?i)-[0-9]{5}-of-[0-9]{5}[.]gguf$")
var reserved = regexp.MustCompile("^(con|prn|aux|nul|com[0-9]|lpt[0-9])$")

type model struct {
	Source string
	SHA256 string
	Format string `json:",omitempty"`
	Path   string `json:",omitempty"`
}

type modelRegistry map[string]model

func (a app) registry() (modelRegistry, error) {
	m := make(modelRegistry)
	err := readJSON(a.path("config", "models.json"), &m)
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	if m == nil {
		m = make(modelRegistry)
	}
	for name := range m {
		if !validAlias(name) {
			return nil, errors.New("invalid alias in model registry")
		}
	}
	return m, err
}

func validAlias(name string) bool {
	return aliasPattern.MatchString(name) && !reserved.MatchString(name)
}

func defaultAlias(filename string) string {
	raw := strings.ToLower(strings.TrimSuffix(filepath.Base(filename), filepath.Ext(filename)))
	var b strings.Builder
	prevDash := false
	for _, r := range raw {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' {
			b.WriteRune(r)
			prevDash = false
		} else if b.Len() > 0 && !prevDash {
			b.WriteByte('-')
			prevDash = true
		}
	}
	alias := strings.TrimRight(b.String(), "-")
	if len(alias) > 80 {
		alias = strings.TrimRight(alias[:80], "-")
	}
	return alias
}

func validateFilename(name string) error {
	base := strings.ToLower(path.Base(name))
	if !strings.HasSuffix(base, ".gguf") || strings.HasPrefix(base, "mmproj") || shardPattern.MatchString(base) {
		return errors.New("expected a single-file text GGUF (split models and projectors are unsupported)")
	}
	return nil
}

func hubArtifact(repo, name string) (artifact, error) {
	if !repoPattern.MatchString(repo) {
		return artifact{}, errors.New("repository must be OWNER/REPO")
	}
	if name != path.Clean(name) || !filepath.IsLocal(filepath.FromSlash(name)) || strings.ContainsAny(name, "\\:") {
		return artifact{}, errors.New("invalid repository file path")
	}
	if !strings.EqualFold(path.Ext(name), ".basalt") {
		if err := validateFilename(name); err != nil {
			return artifact{}, err
		}
	}
	var info struct{ SHA string }
	if err := getJSON(hf+"/api/models/"+repo, &info); err != nil {
		return artifact{}, err
	}
	if len(info.SHA) != 40 {
		return artifact{}, errors.New("invalid Hub revision")
	}
	for _, r := range info.SHA {
		if !(r >= 'a' && r <= 'f' || r >= '0' && r <= '9') {
			return artifact{}, errors.New("invalid Hub revision")
		}
	}
	body := struct {
		Paths []string `json:"paths"`
	}{[]string{name}}
	var entries []struct {
		Path string
		Size int64
		LFS  *struct {
			OID  string
			Size int64
		}
	}
	if err := postJSON(hf+"/api/models/"+repo+"/paths-info/"+info.SHA, body, &entries); err != nil {
		return artifact{}, err
	}
	for _, entry := range entries {
		if entry.Path != name || entry.LFS == nil || entry.Size != entry.LFS.Size {
			continue
		}
		parts := strings.Split(name, "/")
		for i := range parts {
			parts[i] = url.PathEscape(parts[i])
		}
		return artifact{hf + "/" + repo + "/resolve/" + info.SHA + "/" + strings.Join(parts, "/"), entry.LFS.OID, entry.Size}, nil
	}
	return artifact{}, errors.New("file not found or Hub omitted LFS integrity metadata")
}

func (a app) modelAliases() ([]string, error) {
	m, err := a.registry()
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(m))
	for name, item := range m {
		if item.Format != "" {
			continue
		}
		info, err := os.Lstat(a.modelPath(name))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("invalid model file for %s", name)
		}
		names = append(names, name)
	}
	sort.Strings(names)
	return names, nil
}

func (a app) registeredModelCount() int {
	m, err := a.registry()
	if err != nil {
		return 0
	}
	count := 0
	for name, item := range m {
		if item.Format != "" {
			count++
			continue
		}
		if info, err := os.Lstat(a.modelPath(name)); err == nil && info.Mode().IsRegular() {
			count++
		}
	}
	return count
}

func (a app) list() error {
	m, err := a.registry()
	if err != nil {
		return err
	}
	names := make([]string, 0, len(m))
	for name := range m {
		names = append(names, name)
	}
	sort.Strings(names)
	count := 0
	for _, name := range names {
		item := m[name]
		info, err := os.Stat(a.registeredPath(name, item))
		if errors.Is(err, os.ErrNotExist) && item.Format != "" {
			if count == 0 {
				heading(tr("Local models", "本地模型"))
			}
			fmt.Printf("  %s  [%s] %s\n", styled(os.Stdout, bold, name), item.engine(), styled(os.Stdout, yellow, tr("(file missing)", "(文件缺失)")))
			count++
			continue
		}
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("invalid model file for %s", name)
		}
		if count == 0 {
			heading(tr("Local models", "本地模型"))
		}
		count++
		size := fmt.Sprintf("%.1f GiB (%d MiB)", float64(info.Size())/(1<<30), info.Size()>>20)
		if item.Format == strataEngine {
			size = fmt.Sprintf("profile file: %d bytes", info.Size())
		}
		fmt.Printf("  %s  [%s]  %s\n", styled(os.Stdout, bold, name), item.engine(), styled(os.Stdout, cyan, size))
		fmt.Println(styled(os.Stdout, dim, "    "+singleLine(item.Source)))
	}
	if count == 0 {
		fmt.Println(styled(os.Stdout, dim, tr("No local models", "暂无本地模型")))
	}
	return nil
}

func (a app) modelPath(alias string) string { return a.path("models", alias+".gguf") }

func (a app) changeModel(command string, args []string) error {
	reg, err := a.registry()
	if err != nil {
		return err
	}
	index := a.path("config", "models.json")
	if command == "uninstall" {
		alias := strings.ToLower(args[0])
		item, ok := reg[alias]
		if !ok {
			return errors.New("no registered model with that alias")
		}
		if item.Path == "" {
			path := a.registeredPath(alias, item)
			if info, err := os.Stat(path); err == nil {
				for other, entry := range reg {
					if other == alias || entry.Path == "" {
						continue
					}
					target, err := os.Stat(entry.Path)
					if err == nil && os.SameFile(info, target) {
						return fmt.Errorf("model file is still referenced by %s; unregister that alias first", other)
					}
				}
			}
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
		delete(reg, alias)
		return writeJSON(index, reg)
	}
	name := args[0]
	if command == "install" {
		name = args[1]
	}
	base := filepath.Base(name)
	format := ""
	switch strings.ToLower(filepath.Ext(base)) {
	case ".basalt":
		format = basaltEngine
	case ".json":
		if command == "import" {
			format = strataEngine
		}
	}
	if format == "" {
		if err := validateFilename(base); err != nil {
			return err
		}
	}
	alias := defaultAlias(base)
	if command == "import" && len(args) == 2 || command == "install" && len(args) == 3 {
		alias = strings.ToLower(args[len(args)-1])
	}
	if !validAlias(alias) {
		return errors.New("supply an alias with up to 80 letters, digits, underscores or dashes")
	}
	if existing, ok := reg[alias]; ok && (existing.Format != "" || format != "") {
		return fmt.Errorf("model alias already exists: %s", alias)
	}
	item := model{Format: format}
	if command == "import" && format != "" {
		path, err := filepath.Abs(name)
		if err != nil {
			return err
		}
		if err := checkExternalModel(path, format); err != nil {
			return err
		}
		item.Path, item.Source = path, path
		reg[alias] = item
		if err := writeJSON(index, reg); err != nil {
			return err
		}
		success("Registered " + alias + " (" + item.engine() + ")")
		return nil
	}
	dst := a.registeredPath(alias, item)
	if _, err := os.Lstat(dst); err == nil {
		return fmt.Errorf("model path already exists: %s", alias)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var staged string
	if command == "install" {
		art, err := hubArtifact(args[0], name)
		if err != nil {
			return err
		}
		if !art.valid() {
			return errors.New("invalid Hugging Face integrity metadata")
		}
		staged = a.path("cache", strings.ToLower(art.Hash)+".part")
		fmt.Printf("Downloading %s (%d MiB)\n", name, art.Size>>20)
		if err := art.fetch(staged); err != nil {
			return err
		}
		item.Source, item.SHA256 = args[0]+"/"+name, art.Hash
	} else {
		src, err := os.Open(name)
		if err != nil {
			return err
		}
		defer src.Close()
		info, err := src.Stat()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return errors.New("import source must be a regular file")
		}
		tmp, err := os.CreateTemp(a.path("cache"), "import-*.part")
		if err != nil {
			return err
		}
		staged = tmp.Name()
		defer os.Remove(staged)
		n, err := io.Copy(tmp, src)
		if err == nil && n != info.Size() {
			err = errors.New("import source changed during copy")
		}
		if err == nil {
			err = tmp.Sync()
		}
		if err := errors.Join(err, tmp.Close()); err != nil {
			return err
		}
		item = model{Source: "local import"}
	}
	if format != "" {
		if err := checkExternalModel(staged, format); err != nil {
			return err
		}
	} else if err := checkGGUF(staged); err != nil {
		return err
	}
	// Write registration first so a crash leaves at most an invisible pending entry.
	reg[alias] = item
	if err := writeJSON(index, reg); err != nil {
		return err
	}
	if err := os.Rename(staged, dst); err != nil {
		return err
	}
	success("Registered " + alias)
	return nil
}

func checkGGUF(name string) error {
	f, err := os.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	header := make([]byte, 24)
	if _, err := io.ReadFull(f, header); err != nil {
		return errors.New("truncated GGUF header")
	}
	if string(header[:4]) != "GGUF" || (header[4] != 2 && header[4] != 3) || header[5] != 0 || header[6] != 0 || header[7] != 0 {
		return errors.New("expected a little-endian GGUF v2/v3 header")
	}
	return nil
}

func (a app) modelPreset() (string, error) {
	reg, err := a.registry()
	if err != nil {
		return "", err
	}
	names := make([]string, 0, len(reg))
	for name := range reg {
		names = append(names, name)
	}
	sort.Strings(names)
	preset := a.path("runtime", "models.ini")
	err = atomicFile(preset, func(w io.Writer) error {
		if _, err := fmt.Fprintln(w, "version = 1"); err != nil {
			return err
		}
		for _, name := range names {
			if reg[name].Format != "" {
				continue
			}
			model := a.modelPath(name)
			info, err := os.Lstat(model)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() || strings.ContainsAny(model, "\r\n") {
				return errors.New("invalid registered model path")
			}
			if _, err := fmt.Fprintf(w, "\n[%s]\nmodel = %s\n", name, filepath.ToSlash(model)); err != nil {
				return err
			}
		}
		return nil
	})
	return preset, err
}
