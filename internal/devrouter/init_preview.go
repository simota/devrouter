package devrouter

import (
	"errors"
	"os"

	"gopkg.in/yaml.v3"
)

const (
	warningComposeMissing = "compose file not found; overrides were not generated"
	warningNoOverrides    = "no overrides were generated; check compose service names or add overrides manually"
)

var (
	ErrInitComposeMissing = errors.New("init compose missing")
	ErrInitOutputExists   = errors.New("init output already exists")
)

type InitPreviewOptions struct {
	RepoPath    string
	ComposePath string
	Stack       string
	Domain      string
}

type InitApplyOptions struct {
	RepoPath    string
	ComposePath string
	Stack       string
	Domain      string
	Force       bool
}

type InitPreviewResult struct {
	OutputPath    string
	Content       string
	Warnings      []string
	ApplyAllowed  bool
	RequiresForce bool
}

func PreviewInitConfig(opts InitPreviewOptions) (InitPreviewResult, error) {
	repoPath, err := resolveRepoDir(opts.RepoPath)
	if err != nil {
		return InitPreviewResult{}, err
	}

	outputPath := resolveOutputPath(repoPath, "")

	config, warnings, composeFound, err := buildInitConfigFile(repoPath, opts.ComposePath, opts.Stack, opts.Domain)
	if err != nil {
		return InitPreviewResult{}, err
	}

	payload, err := yaml.Marshal(config)
	if err != nil {
		return InitPreviewResult{}, err
	}

	requiresForce, err := outputExists(outputPath)
	if err != nil {
		return InitPreviewResult{}, err
	}

	return InitPreviewResult{
		OutputPath:    outputPath,
		Content:       string(payload),
		Warnings:      warnings,
		ApplyAllowed:  composeFound,
		RequiresForce: requiresForce,
	}, nil
}

func ApplyInitConfig(opts InitApplyOptions) (InitPreviewResult, error) {
	preview, err := PreviewInitConfig(InitPreviewOptions{
		RepoPath:    opts.RepoPath,
		ComposePath: opts.ComposePath,
		Stack:       opts.Stack,
		Domain:      opts.Domain,
	})
	if err != nil {
		return InitPreviewResult{}, err
	}

	if !preview.ApplyAllowed {
		return preview, ErrInitComposeMissing
	}

	if preview.RequiresForce && !opts.Force {
		return preview, ErrInitOutputExists
	}

	if err := writeConfigFile(preview.OutputPath, []byte(preview.Content)); err != nil {
		return preview, err
	}

	return preview, nil
}

func outputExists(path string) (bool, error) {
	_, err := os.Stat(path)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return false, err
}
