package cmap

import (
	"embed"
	"errors"
	"strings"
	"sync"
)

//go:embed bcmaps/*.bcmap
var bcmaps embed.FS

var ErrUnknown = errors.New("cmap: unknown predefined cmap")

var (
	predMu    sync.Mutex
	predCache = map[string]*CMap{}
)

func identity(name string, vertical bool) *CMap {
	c := New()
	c.Name = name
	c.Registry, c.Ordering = "Adobe", "Identity"
	c.Vertical = vertical
	c.AddSpace(2, 0, 0xffff)
	c.MapCID(0, 0xffff, 0)
	c.Finish()
	return c
}

func Predefined(name string) (*CMap, error) {
	predMu.Lock()
	defer predMu.Unlock()
	return predefined(name, 0)
}

func predefined(name string, depth int) (*CMap, error) {
	if c, ok := predCache[name]; ok {
		return c, nil
	}
	if depth > 8 || strings.ContainsAny(name, "/\\") {
		return nil, ErrUnknown
	}
	var c *CMap
	switch name {
	case "Identity-H":
		c = identity(name, false)
	case "Identity-V":
		c = identity(name, true)
	default:
		data, err := bcmaps.ReadFile("bcmaps/" + name + ".bcmap")
		if err != nil {
			return nil, ErrUnknown
		}
		c, err = ParseBinary(data, func(u string) (*CMap, error) { return predefined(u, depth+1) })
		if err != nil {
			return nil, err
		}
		c.Name = name
		if c.Registry == "" {
			c.Registry, c.Ordering = rosFor(name)
		}
	}
	predCache[name] = c
	return c, nil
}

func rosFor(name string) (string, string) {
	switch {
	case strings.Contains(name, "GB") || strings.HasPrefix(name, "Adobe-GB1"):
		return "Adobe", "GB1"
	case strings.Contains(name, "CNS") || strings.Contains(name, "B5") || strings.Contains(name, "ETen") || strings.Contains(name, "HKscs") || strings.HasPrefix(name, "ETHK"):
		return "Adobe", "CNS1"
	case strings.Contains(name, "KS") || strings.Contains(name, "Korea") || strings.Contains(name, "KSC"):
		return "Adobe", "Korea1"
	case strings.Contains(name, "JIS") || strings.Contains(name, "RKSJ") || strings.Contains(name, "EUC") || strings.Contains(name, "Japan") || strings.HasPrefix(name, "78") || strings.HasPrefix(name, "83") || strings.HasPrefix(name, "90") || strings.Contains(name, "Hankaku") || strings.Contains(name, "Hiragana") || strings.Contains(name, "Katakana") || strings.Contains(name, "Roman") || strings.Contains(name, "WP-Symbol") || name == "H" || name == "V" || strings.HasPrefix(name, "Ext") || strings.HasPrefix(name, "Add") || strings.HasPrefix(name, "NWP"):
		return "Adobe", "Japan1"
	}
	return "", ""
}

func IsPredefined(name string) bool {
	if name == "Identity-H" || name == "Identity-V" {
		return true
	}
	_, err := bcmaps.Open("bcmaps/" + name + ".bcmap")
	return err == nil
}

func UCS2(ordering string) (*CMap, error) {
	switch ordering {
	case "GB1", "CNS1", "Japan1", "Korea1":
		return Predefined("Adobe-" + ordering + "-UCS2")
	}
	return nil, ErrUnknown
}

func UnicodeCMap(ordering string, vertical bool) (*CMap, error) {
	suffix := "-H"
	if vertical {
		suffix = "-V"
	}
	switch ordering {
	case "GB1":
		return Predefined("UniGB-UCS2" + suffix)
	case "CNS1":
		return Predefined("UniCNS-UCS2" + suffix)
	case "Japan1":
		return Predefined("UniJIS-UCS2" + suffix)
	case "Korea1":
		return Predefined("UniKS-UCS2" + suffix)
	}
	return nil, ErrUnknown
}
