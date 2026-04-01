// Copyright (c) 2026, R.I. Pienaar and the Choria Project contributors
//
// SPDX-License-Identifier: Apache-2.0

package freebsd

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/choria-io/ccm/model"
)

var (
	// startPollInterval is how often we check whether a service has come up after starting
	startPollInterval = 500 * time.Millisecond
	// startPollTimeout is the maximum time we wait for a service to reach running state
	startPollTimeout = 10 * time.Second
)

const ProviderName = "freebsd"

// Provider manages services using the FreeBSD rc.d system via the service(8)
// and sysrc(8) commands
type Provider struct {
	log    model.Logger
	runner model.CommandRunner
}

// NewFreeBSDProvider creates a new FreeBSD service provider
func NewFreeBSDProvider(log model.Logger, runner model.CommandRunner) (*Provider, error) {
	return &Provider{log: log, runner: runner}, nil
}

// Name returns the provider name
func (p *Provider) Name() string {
	return ProviderName
}

// We ensure that any user of this provider in the same process will not call service multiple times
func (p *Provider) execute(ctx context.Context, cmd string, args ...string) (stdout []byte, stderr []byte, exitCode int, err error) {
	model.ServiceGlobalLock.Lock()
	defer model.ServiceGlobalLock.Unlock()

	return p.runner.Execute(ctx, cmd, args...)
}

func (p *Provider) Enable(ctx context.Context, service string) error {
	_, _, _, err := p.execute(ctx, "sysrc", fmt.Sprintf("%s=YES", rcVarName(service)))
	return err
}

func (p *Provider) Disable(ctx context.Context, service string) error {
	_, _, _, err := p.execute(ctx, "sysrc", "-x", rcVarName(service))
	return err
}

func (p *Provider) Start(ctx context.Context, service string) error {
	_, _, exitcode, err := p.execute(ctx, "service", service, "start")
	if err != nil {
		return err
	}

	if exitcode != 0 {
		return fmt.Errorf("failed to start service %q: service exited %d", service, exitcode)
	}

	// FreeBSD rc scripts return as soon as the process is spawned, before it is
	// guaranteed to be running. Poll status briefly to confirm it comes up.
	return p.waitForRunning(ctx, service)
}

func (p *Provider) Stop(ctx context.Context, service string) error {
	_, _, exitcode, err := p.execute(ctx, "service", service, "stop")
	if err != nil {
		return err
	}

	if exitcode != 0 {
		return fmt.Errorf("failed to stop service %q: service exited %d", service, exitcode)
	}

	return nil
}

func (p *Provider) Restart(ctx context.Context, service string) error {
	_, _, exitcode, err := p.execute(ctx, "service", service, "restart")
	if err != nil {
		return err
	}

	if exitcode != 0 {
		return fmt.Errorf("failed to restart service %q: service exited %d", service, exitcode)
	}

	// Same as Start: poll until the service is confirmed running after restart.
	return p.waitForRunning(ctx, service)
}

// waitForRunning polls service status after a start or restart until the service
// is confirmed running or the timeout is reached. This is necessary because
// FreeBSD rc scripts return before the daemon is guaranteed to be up.
func (p *Provider) waitForRunning(ctx context.Context, service string) error {
	deadline := time.Now().Add(startPollTimeout)

	for time.Now().Before(deadline) {
		active, err := p.isActive(ctx, service)
		if err != nil {
			return err
		}
		if active {
			return nil
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(startPollInterval):
		}
	}

	return fmt.Errorf("service %q did not reach running state within %s", service, startPollTimeout)
}

func (p *Provider) Status(ctx context.Context, service string) (*model.ServiceState, error) {
	isActive, err := p.isActive(ctx, service)
	if err != nil {
		return nil, err
	}

	isEnabled, err := p.isEnabled(ctx, service)
	if err != nil {
		return nil, err
	}

	ensure := model.ServiceEnsureStopped
	if isActive {
		ensure = model.ServiceEnsureRunning
	}

	return &model.ServiceState{
		CommonResourceState: model.NewCommonResourceState(model.ResourceStatusServiceProtocol, model.ServiceTypeName, service, ensure),
		Metadata: &model.ServiceMetadata{
			Name:     service,
			Provider: ProviderName,
			Enabled:  isEnabled,
			Running:  isActive,
		},
	}, nil
}

// isActive checks whether a service is currently running. Any non-zero exit
// code from `service <name> status` is treated as not running (D3).
func (p *Provider) isActive(ctx context.Context, service string) (bool, error) {
	_, _, exitcode, err := p.execute(ctx, "service", service, "status")
	if err != nil {
		return false, err
	}

	return exitcode == 0, nil
}

// isEnabled checks whether a service is enabled in rc.conf via sysrc(8).
// An unset variable is treated as disabled (D2).
func (p *Provider) isEnabled(ctx context.Context, service string) (bool, error) {
	stdout, _, exitcode, err := p.execute(ctx, "sysrc", "-n", rcVarName(service))
	if err != nil {
		return false, err
	}

	// Non-zero exit means the variable is not set in rc.conf — treat as disabled (D2)
	if exitcode != 0 {
		return false, nil
	}

	return strings.TrimSpace(string(stdout)) == "YES", nil
}

// rcVarName converts a service name to its rc.conf variable name.
// FreeBSD uses <service>_enable as the variable, with hyphens replaced by underscores.
// e.g. "nginx" -> "nginx_enable", "php-fpm" -> "php_fpm_enable"
func rcVarName(service string) string {
	return strings.ReplaceAll(service, "-", "_") + "_enable"
}
