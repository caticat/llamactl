package main

import (
	"errors"
	"strings"
)

var uiLang = "en"

func setLang(value string) error {
	v := strings.ToLower(strings.TrimSpace(value))
	switch {
	case v == "", v == "en", strings.HasPrefix(v, "en-"), strings.HasPrefix(v, "en_"):
		uiLang = "en"
		return nil
	case v == "zh", strings.HasPrefix(v, "zh-"), strings.HasPrefix(v, "zh_"):
		uiLang = "zh"
		return nil
	default:
		return errors.New("unsupported --lang value (use en or zh)")
	}
}

func isZH() bool { return uiLang == "zh" }

func tr(en, zh string) string {
	if isZH() {
		return zh
	}
	return en
}
