package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type repositorySearch struct {
	next         string
	limit, count int
	seen         map[string]bool
}

func newRepositorySearch(query string, limit int) *repositorySearch {
	q := url.Values{"search": {query}, "filter": {"gguf"}, "limit": {"20"}}
	return &repositorySearch{next: hf + "/api/models?" + q.Encode(), limit: limit, seen: make(map[string]bool)}
}

func (s *repositorySearch) page() ([]string, error) {
	for s.next != "" {
		names, next, err := readRepositoryPage(s.next)
		if err != nil {
			return nil, err
		}
		if s.seen[next] || next == s.next {
			return nil, errors.New("Hugging Face repeated a search cursor")
		}
		s.seen[s.next] = true
		s.next = next
		if s.limit > 0 && len(names) >= s.limit-s.count {
			names = names[:s.limit-s.count]
			s.next = ""
		}
		s.count += len(names)
		if len(names) > 0 {
			return names, nil
		}
	}
	return nil, nil
}

func readRepositoryPage(address string) ([]string, string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, "", err
	}
	resp, err := transferClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("Hugging Face search: %s", resp.Status)
	}
	var items []struct{ ID string }
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&items); err != nil {
		return nil, "", err
	}
	var names []string
	for _, item := range items {
		if repoPattern.MatchString(item.ID) {
			names = append(names, item.ID)
		}
	}
	for _, header := range resp.Header.Values("Link") {
		for _, link := range strings.Split(header, ",") {
			target, attributes, ok := strings.Cut(strings.TrimSpace(link), ">")
			if !ok || !strings.HasPrefix(target, "<") {
				continue
			}
			for _, attribute := range strings.Split(attributes, ";") {
				if strings.TrimSpace(attribute) != "rel=\"next\"" {
					continue
				}
				next, err := req.URL.Parse(strings.TrimPrefix(target, "<"))
				if err != nil || next.Scheme != "https" || next.Host != req.URL.Host || next.User != nil || next.Path != "/api/models" {
					return nil, "", errors.New("unexpected Hugging Face pagination URL")
				}
				return names, next.String(), nil
			}
		}
	}
	return names, "", nil
}

func search(args []string, m *menu) (string, error) {
	f := flag.NewFlagSet("search", flag.ContinueOnError)
	limit := f.Int("limit", 0, "maximum total results (0 means unlimited)")
	urls := f.Bool("urls", false, "show full repository URLs instead of IDs")
	if err := f.Parse(args); err != nil {
		return "", err
	}
	query := strings.TrimSpace(strings.Join(f.Args(), " "))
	if query == "" {
		return "", errors.New("usage: search [--limit N] [--urls] QUERY")
	}
	if *limit < 0 {
		return "", errors.New("search limit must be nonnegative")
	}
	pager := newRepositorySearch(query, *limit)
	if m != nil {
		return browseRepositories(pager, m, *urls)
	}
	for pager.next != "" {
		names, err := pager.page()
		if err != nil {
			return "", err
		}
		for _, name := range names {
			fmt.Println(repositoryDisplay(name, *urls))
		}
	}
	return "", nil
}

func repositoryDisplay(name string, urls bool) string {
	if urls {
		return hf + "/" + name
	}
	return name
}

func browseRepositories(pager *repositorySearch, m *menu, urls bool) (string, error) {
	first, err := pager.page()
	if err != nil {
		return "", err
	}
	if len(first) == 0 {
		fmt.Fprintln(m.out, tr("No matching GGUF repositories", "未找到匹配的 GGUF 仓库"))
		return "", nil
	}
	pages := [][]string{first}
	index := 0
	for {
		names := pages[index]
		fmt.Fprintf(m.out, tr("Hugging Face GGUF | Page %d\n", "Hugging Face GGUF | 第 %d 页\n"), index+1)
		for i, name := range names {
			fmt.Fprintf(m.out, " %2d. %s\n", i+1, repositoryDisplay(name, urls))
		}
		if index > 0 {
			fmt.Fprintln(m.out, tr(" p. Previous page", " p. 上一页"))
		}
		if index+1 < len(pages) || pager.next != "" {
			fmt.Fprintln(m.out, tr(" n. Next page", " n. 下一页"))
		}
		value, err := m.input(tr("Select a repository (Enter returns): ", "输入仓库编号（回车返回）: "))
		if errors.Is(err, errCancelled) {
			return "", nil
		}
		if err != nil {
			return "", err
		}
		switch strings.ToLower(value) {
		case "", "0", "q":
			return "", nil
		case "p":
			if index > 0 {
				index--
			}
		case "n":
			if index+1 == len(pages) && pager.next != "" {
				next, err := pager.page()
				if err != nil {
					fmt.Fprintln(m.out, err)
					continue
				}
				if len(next) > 0 {
					pages = append(pages, next)
				}
			}
			if index+1 < len(pages) {
				index++
			}
		default:
			number, err := strconv.Atoi(value)
			if err == nil && number >= 1 && number <= len(names) {
				return names[number-1], nil
			}
			fmt.Fprintln(m.out, tr("Choose a listed option.", "请选择列表中的选项。"))
		}
	}
}
