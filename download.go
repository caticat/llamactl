package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

var transferClient = &http.Client{}

func githubEnvToken() string {
	if token := strings.TrimSpace(os.Getenv("GH_TOKEN")); token != "" {
		return token
	}
	return strings.TrimSpace(os.Getenv("GITHUB_TOKEN"))
}

func doJSONRequest(address, bearer string) (*http.Response, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", address, nil)
	if err != nil {
		return nil, err
	}
	if req.URL.Host == "api.github.com" {
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		req.Header.Set("Accept", "application/vnd.github+json")
	}
	return transferClient.Do(req)
}

func getJSON(address string, dst any) error {
	token := githubEnvToken()
	resp, err := doJSONRequest(address, token)
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK && resp.Request.URL.Host == "api.github.com" && resp.Header.Get("X-RateLimit-Remaining") == "0" && token == "" {
		if cliToken := githubCLIToken(); cliToken != "" {
			resp.Body.Close()
			resp, err = doJSONRequest(address, cliToken)
			if err != nil {
				return err
			}
		}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		if resp.Request.URL.Host == "api.github.com" && resp.Header.Get("X-RateLimit-Remaining") == "0" {
			return errors.New("GitHub API rate limit reached; retry later, run gh auth login, or set GH_TOKEN")
		}
		return fmt.Errorf("%s: %s", resp.Request.URL.Host, resp.Status)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(dst)
}

type artifact struct {
	URL, Hash string
	Size      int64
}

func (art artifact) valid() bool {
	hash, err := hex.DecodeString(art.Hash)
	return art.Size > 0 && err == nil && len(hash) == sha256.Size
}

func (art artifact) verify(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return err
	}
	if n != art.Size || !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), art.Hash) {
		return errors.New("download failed size or SHA-256 verification")
	}
	return nil
}

func (art artifact) fetch(path string) error {
	if !art.valid() {
		return errors.New("invalid download metadata")
	}
	meter := newTransferMeter(0, art.Size)
	defer meter.finish()
	return art.fetchWithMeter(context.Background(), path, meter)
}

func (art artifact) fetchWithMeter(parent context.Context, path string, meter *transferMeter) error {
	if !art.valid() {
		return errors.New("upstream did not supply a valid size and SHA-256")
	}
	var offset int64
	if info, err := os.Stat(path); err == nil {
		offset = info.Size()
		if offset == art.Size {
			if art.verify(path) == nil {
				meter.creditCached(art.Size)
				return nil
			}
			if err := os.Remove(path); err != nil {
				return err
			}
			offset = 0
		}
		if offset > art.Size {
			offset = 0
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	ctx, cancel := context.WithTimeout(parent, 6*time.Hour)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", art.URL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept-Encoding", "identity")
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}
	resp, err := transferClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
		offset = 0
	case http.StatusPartialContent:
		want := fmt.Sprintf("bytes %d-%d/%d", offset, art.Size-1, art.Size)
		if offset == 0 || resp.Header.Get("Content-Range") != want {
			return errors.New("unexpected download Content-Range")
		}
	default:
		return fmt.Errorf("download failed: %s", resp.Status)
	}
	flags := os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	if offset > 0 {
		flags = os.O_WRONLY | os.O_APPEND
	}
	f, err := os.OpenFile(path, flags, 0600)
	if err != nil {
		return err
	}
	meter.creditCached(offset)
	n, err := io.Copy(f, io.TeeReader(io.LimitReader(resp.Body, art.Size-offset+1), meter))
	if err == nil {
		err = f.Sync()
	}
	err = errors.Join(err, f.Close())
	if err != nil {
		return err
	}
	if offset+n != art.Size {
		return fmt.Errorf("incomplete download (%d of %d bytes)", offset+n, art.Size)
	}
	if err := art.verify(path); err != nil {
		return errors.Join(err, os.Remove(path))
	}
	return nil
}
