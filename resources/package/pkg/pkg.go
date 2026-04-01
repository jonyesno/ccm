// Copyright (c) 2026, R.I. Pienaar and the Choria Project contributors
//
// SPDX-License-Identifier: Apache-2.0

package pkg

import (
	"context"
	"fmt"
	"strings"

	iu "github.com/choria-io/ccm/internal/util"
	"github.com/choria-io/ccm/model"
)

const ProviderName = "pkg"

// Provider manages packages using the FreeBSD pkg package manager
type Provider struct {
	log    model.Logger
	runner model.CommandRunner
}

// NewPkgProvider creates a new FreeBSD pkg package provider
func NewPkgProvider(log model.Logger, runner model.CommandRunner) (*Provider, error) {
	return &Provider{log: log, runner: runner}, nil
}

// Name returns the provider name
func (p *Provider) Name() string {
	return ProviderName
}

// We ensure that any user of this provider in the same process will not call pkg multiple times
func (p *Provider) execute(ctx context.Context, cmd string, args ...string) (stdout []byte, stderr []byte, exitCode int, err error) {
	model.PackageGlobalLock.Lock()
	defer model.PackageGlobalLock.Unlock()

	return p.runner.Execute(ctx, cmd, args...)
}

func (p *Provider) Install(ctx context.Context, pkg string, version string) error {
	pkgArg := pkg

	switch version {
	case model.PackageEnsureLatest:
		latest, err := p.latestAvailable(ctx, pkg)
		if err != nil {
			return err
		}
		p.log.Debug("Found latest candidate", "candidate", latest)
		pkgArg = fmt.Sprintf("%s-%s", pkg, latest)

	case model.EnsurePresent:
		pkgArg = pkg

	default:
		pkgArg = fmt.Sprintf("%s-%s", pkg, version)
	}

	_, stderr, exitcode, err := p.execute(ctx, "pkg", "install", "-y", pkgArg)
	if err != nil {
		return err
	}

	if exitcode != 0 {
		return fmt.Errorf("failed to install package %q, pkg exited %d: %s", pkg, exitcode, strings.TrimSpace(string(stderr)))
	}

	return nil
}

func (p *Provider) Upgrade(ctx context.Context, pkg string, version string) error {
	return p.Install(ctx, pkg, version)
}

// Downgrade is not supported by the pkg package manager
func (p *Provider) Downgrade(_ context.Context, pkg string, _ string) error {
	return fmt.Errorf("downgrade of %q is not supported by the pkg provider; manage the version via repository configuration", pkg)
}

func (p *Provider) Uninstall(ctx context.Context, pkg string) error {
	_, stderr, exitcode, err := p.execute(ctx, "pkg", "delete", "-y", pkg)
	if err != nil {
		return fmt.Errorf("failed to uninstall %s: %w", pkg, err)
	}

	if exitcode != 0 {
		return fmt.Errorf("failed to uninstall %s: %s", pkg, strings.TrimSpace(string(stderr)))
	}

	return nil
}

func (p *Provider) Status(ctx context.Context, pkg string) (*model.PackageState, error) {
	// Check if the package is installed; pkg info -e exits 0 if yes, 70 if no
	_, _, exitcode, err := p.execute(ctx, "pkg", "info", "-e", pkg)
	if err != nil {
		return nil, err
	}

	if exitcode != 0 {
		return &model.PackageState{
			CommonResourceState: model.NewCommonResourceState(model.ResourceStatusPackageProtocol, model.PackageTypeName, pkg, model.EnsureAbsent),
			Metadata: &model.PackageMetadata{
				Name:     pkg,
				Provider: ProviderName,
				Version:  "absent",
			},
		}, nil
	}

	// Package is installed — query full metadata: name, version, arch
	stdout, _, _, err := p.execute(ctx, "pkg", "query", "%n %v %q", pkg)
	if err != nil {
		return nil, err
	}

	name, version, arch, err := parseQueryOutput(strings.TrimSpace(string(stdout)))
	if err != nil {
		return nil, fmt.Errorf("failed to parse pkg query output for %s: %w", pkg, err)
	}

	return &model.PackageState{
		CommonResourceState: model.NewCommonResourceState(model.ResourceStatusPackageProtocol, model.PackageTypeName, pkg, version),
		Metadata: &model.PackageMetadata{
			Name:     name,
			Version:  version,
			Arch:     arch,
			Provider: ProviderName,
		},
	}, nil
}

func (p *Provider) VersionCmp(versionA, versionB string, ignoreTrailingZeroes bool) (int, error) {
	return iu.VersionCmp(versionA, versionB, ignoreTrailingZeroes), nil
}

// latestAvailable queries the local repo catalog for the latest available version.
// Note: this reflects the local cache; run `pkg update` separately to refresh it.
func (p *Provider) latestAvailable(ctx context.Context, pkg string) (string, error) {
	p.log.Debug("Querying local pkg repo cache for latest version; run 'pkg update' to refresh", "package", pkg)

	stdout, _, exitcode, err := p.execute(ctx, "pkg", "rquery", "%v", pkg)
	if err != nil {
		return "", err
	}

	if exitcode != 0 || len(strings.TrimSpace(string(stdout))) == 0 {
		return "", fmt.Errorf("could not determine latest available version for %q from local repo cache", pkg)
	}

	return strings.TrimSpace(string(stdout)), nil
}

// parseQueryOutput parses the output of `pkg query "%n %v %q" <pkg>` into name, version, arch
func parseQueryOutput(output string) (name, version, arch string, err error) {
	parts := strings.Fields(output)
	if len(parts) != 3 {
		return "", "", "", fmt.Errorf("unexpected output %q: want 3 fields, got %d", output, len(parts))
	}

	return parts[0], parts[1], parts[2], nil
}
