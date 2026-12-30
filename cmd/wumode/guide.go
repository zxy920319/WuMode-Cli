package main

import (
	"embed"
	"fmt"
	"io"
	"io/fs"
	"sort"
	"strings"
)

//go:embed guides/*.md
var sharedGuides embed.FS

func guideTopics() (map[string]string, error) {
	topics := map[string]string{}
	paths, err := fs.Glob(sharedGuides, "guides/*.md")
	if err != nil {
		return nil, err
	}
	for _, p := range paths {
		data, err := sharedGuides.ReadFile(p)
		if err != nil {
			return nil, err
		}
		topics[strings.TrimSuffix(strings.TrimPrefix(p, "guides/"), ".md")] = string(data)
	}
	paths, err = fs.Glob(modules, "skills/*/guide.md")
	if err != nil {
		return nil, err
	}
	for _, p := range paths {
		data, err := modules.ReadFile(p)
		if err != nil {
			return nil, err
		}
		chunks := strings.Split(string(data), "<!-- topic ")
		if len(chunks) < 2 || strings.TrimSpace(chunks[0]) != "" {
			return nil, invalid
		}
		for _, s := range chunks[1:] {
			key, body, ok := strings.Cut(s, " -->")
			if !ok || key == "" || topics[key] != "" || strings.TrimSpace(body) == "" {
				return nil, invalid
			}
			topics[key] = strings.TrimSpace(body) + "\n"
		}
	}
	return topics, nil
}

func guideCommand(args []string, out io.Writer) error {
	topics, err := guideTopics()
	if err != nil {
		return err
	}
	if len(args) == 0 {
		names := make([]string, 0, len(topics))
		for name := range topics {
			names = append(names, name)
		}
		sort.Strings(names)
		_, err = fmt.Fprintln(out, strings.Join(names, " "))
		return err
	}
	if len(args) != 1 || topics[args[0]] == "" {
		return fmt.Errorf("unknown guide topic. Run wumode guide")
	}
	_, err = io.WriteString(out, topics[args[0]])
	return err
}
