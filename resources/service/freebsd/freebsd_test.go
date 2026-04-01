// Copyright (c) 2026, R.I. Pienaar and the Choria Project contributors
//
// SPDX-License-Identifier: Apache-2.0

package freebsd

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"go.uber.org/mock/gomock"

	"github.com/choria-io/ccm/model"
	"github.com/choria-io/ccm/model/modelmocks"
)

func TestFreeBSDServiceProvider(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Resources/Service/FreeBSD")
}

var _ = Describe("FreeBSD Service Provider", func() {
	var (
		mockctl  *gomock.Controller
		logger   *modelmocks.MockLogger
		runner   *modelmocks.MockCommandRunner
		provider *Provider
		err      error
	)

	BeforeEach(func() {
		mockctl = gomock.NewController(GinkgoT())
		logger = modelmocks.NewMockLogger(mockctl)
		runner = modelmocks.NewMockCommandRunner(mockctl)

		logger.EXPECT().Debug(gomock.Any(), gomock.Any()).AnyTimes()
		logger.EXPECT().Info(gomock.Any(), gomock.Any()).AnyTimes()

		provider, err = NewFreeBSDProvider(logger, runner)
		Expect(err).ToNot(HaveOccurred())
	})

	AfterEach(func() {
		mockctl.Finish()
	})

	Describe("Name", func() {
		It("Should return freebsd", func() {
			Expect(provider.Name()).To(Equal("freebsd"))
		})
	})

	Describe("rcVarName", func() {
		DescribeTable("converts service names to rc.conf variable names",
			func(service, expected string) {
				Expect(rcVarName(service)).To(Equal(expected))
			},
			Entry("plain name", "nginx", "nginx_enable"),
			Entry("hyphenated name", "php-fpm", "php_fpm_enable"),
			Entry("multiple hyphens", "some-long-service", "some_long_service_enable"),
		)
	})

	Describe("isEnabled", func() {
		It("Should return true when sysrc reports YES", func() {
			runner.EXPECT().Execute(gomock.Any(), "sysrc", "-n", "nginx_enable").Times(1).
				DoAndReturn(func(_ context.Context, _ string, _ ...string) ([]byte, []byte, int, error) {
					stdout, err := os.ReadFile("testdata/sysrc_enabled_yes.txt")
					Expect(err).ToNot(HaveOccurred())
					return stdout, nil, 0, nil
				})

			enabled, err := provider.isEnabled(context.Background(), "nginx")
			Expect(err).ToNot(HaveOccurred())
			Expect(enabled).To(BeTrue())
		})

		It("Should return false when sysrc reports NO", func() {
			runner.EXPECT().Execute(gomock.Any(), "sysrc", "-n", "nginx_enable").Times(1).
				DoAndReturn(func(_ context.Context, _ string, _ ...string) ([]byte, []byte, int, error) {
					stdout, err := os.ReadFile("testdata/sysrc_enabled_no.txt")
					Expect(err).ToNot(HaveOccurred())
					return stdout, nil, 0, nil
				})

			enabled, err := provider.isEnabled(context.Background(), "nginx")
			Expect(err).ToNot(HaveOccurred())
			Expect(enabled).To(BeFalse())
		})

		It("Should return false when variable is not set in rc.conf (non-zero exit)", func() {
			// sysrc exits non-zero when the variable does not exist — treat as disabled (D2)
			runner.EXPECT().Execute(gomock.Any(), "sysrc", "-n", "nginx_enable").Times(1).
				Return([]byte(""), []byte("sysrc: unknown variable 'nginx_enable'"), 1, nil)

			enabled, err := provider.isEnabled(context.Background(), "nginx")
			Expect(err).ToNot(HaveOccurred())
			Expect(enabled).To(BeFalse())
		})

		It("Should propagate runner errors", func() {
			runner.EXPECT().Execute(gomock.Any(), "sysrc", "-n", "nginx_enable").Times(1).
				Return(nil, nil, 0, fmt.Errorf("exec failed"))

			_, err := provider.isEnabled(context.Background(), "nginx")
			Expect(err).To(HaveOccurred())
		})

		It("Should use correct rc.conf variable name for hyphenated services", func() {
			runner.EXPECT().Execute(gomock.Any(), "sysrc", "-n", "php_fpm_enable").Times(1).
				Return([]byte("YES\n"), nil, 0, nil)

			enabled, err := provider.isEnabled(context.Background(), "php-fpm")
			Expect(err).ToNot(HaveOccurred())
			Expect(enabled).To(BeTrue())
		})
	})

	Describe("isActive", func() {
		It("Should return true when service status exits 0", func() {
			runner.EXPECT().Execute(gomock.Any(), "service", "nginx", "status").Times(1).
				DoAndReturn(func(_ context.Context, _ string, _ ...string) ([]byte, []byte, int, error) {
					stdout, err := os.ReadFile("testdata/service_status_running.txt")
					Expect(err).ToNot(HaveOccurred())
					return stdout, nil, 0, nil
				})

			active, err := provider.isActive(context.Background(), "nginx")
			Expect(err).ToNot(HaveOccurred())
			Expect(active).To(BeTrue())
		})

		It("Should return false for any non-zero exit code (D3)", func() {
			runner.EXPECT().Execute(gomock.Any(), "service", "nginx", "status").Times(1).
				DoAndReturn(func(_ context.Context, _ string, _ ...string) ([]byte, []byte, int, error) {
					stdout, err := os.ReadFile("testdata/service_status_stopped.txt")
					Expect(err).ToNot(HaveOccurred())
					return stdout, nil, 1, nil
				})

			active, err := provider.isActive(context.Background(), "nginx")
			Expect(err).ToNot(HaveOccurred())
			Expect(active).To(BeFalse())
		})

		It("Should treat exit code 3 as not running", func() {
			runner.EXPECT().Execute(gomock.Any(), "service", "nginx", "status").Times(1).
				Return([]byte("nginx is not running.\n"), nil, 3, nil)

			active, err := provider.isActive(context.Background(), "nginx")
			Expect(err).ToNot(HaveOccurred())
			Expect(active).To(BeFalse())
		})

		It("Should propagate runner errors", func() {
			runner.EXPECT().Execute(gomock.Any(), "service", "nginx", "status").Times(1).
				Return(nil, nil, 0, fmt.Errorf("exec failed"))

			_, err := provider.isActive(context.Background(), "nginx")
			Expect(err).To(HaveOccurred())
		})
	})

	Describe("Status", func() {
		It("Should report running and enabled service correctly", func() {
			runner.EXPECT().Execute(gomock.Any(), "service", "nginx", "status").Times(1).
				Return([]byte("nginx is running as pid 1234.\n"), nil, 0, nil)
			runner.EXPECT().Execute(gomock.Any(), "sysrc", "-n", "nginx_enable").Times(1).
				Return([]byte("YES\n"), nil, 0, nil)

			status, err := provider.Status(context.Background(), "nginx")
			Expect(err).ToNot(HaveOccurred())
			Expect(status.Ensure).To(Equal(model.ServiceEnsureRunning))
			Expect(status.Metadata.Running).To(BeTrue())
			Expect(status.Metadata.Enabled).To(BeTrue())
			Expect(status.Metadata.Provider).To(Equal("freebsd"))
			Expect(status.Metadata.Name).To(Equal("nginx"))
		})

		It("Should report stopped and disabled service correctly", func() {
			runner.EXPECT().Execute(gomock.Any(), "service", "nginx", "status").Times(1).
				Return([]byte("nginx is not running.\n"), nil, 1, nil)
			runner.EXPECT().Execute(gomock.Any(), "sysrc", "-n", "nginx_enable").Times(1).
				Return([]byte("NO\n"), nil, 0, nil)

			status, err := provider.Status(context.Background(), "nginx")
			Expect(err).ToNot(HaveOccurred())
			Expect(status.Ensure).To(Equal(model.ServiceEnsureStopped))
			Expect(status.Metadata.Running).To(BeFalse())
			Expect(status.Metadata.Enabled).To(BeFalse())
		})

		It("Should report running but disabled service correctly", func() {
			runner.EXPECT().Execute(gomock.Any(), "service", "nginx", "status").Times(1).
				Return([]byte("nginx is running as pid 1234.\n"), nil, 0, nil)
			runner.EXPECT().Execute(gomock.Any(), "sysrc", "-n", "nginx_enable").Times(1).
				Return([]byte("NO\n"), nil, 0, nil)

			status, err := provider.Status(context.Background(), "nginx")
			Expect(err).ToNot(HaveOccurred())
			Expect(status.Ensure).To(Equal(model.ServiceEnsureRunning))
			Expect(status.Metadata.Running).To(BeTrue())
			Expect(status.Metadata.Enabled).To(BeFalse())
		})

		It("Should report stopped but enabled service correctly", func() {
			runner.EXPECT().Execute(gomock.Any(), "service", "nginx", "status").Times(1).
				Return([]byte("nginx is not running.\n"), nil, 1, nil)
			runner.EXPECT().Execute(gomock.Any(), "sysrc", "-n", "nginx_enable").Times(1).
				Return([]byte("YES\n"), nil, 0, nil)

			status, err := provider.Status(context.Background(), "nginx")
			Expect(err).ToNot(HaveOccurred())
			Expect(status.Ensure).To(Equal(model.ServiceEnsureStopped))
			Expect(status.Metadata.Running).To(BeFalse())
			Expect(status.Metadata.Enabled).To(BeTrue())
		})

		It("Should report never-enabled service as disabled", func() {
			runner.EXPECT().Execute(gomock.Any(), "service", "nginx", "status").Times(1).
				Return([]byte("nginx is not running.\n"), nil, 1, nil)
			runner.EXPECT().Execute(gomock.Any(), "sysrc", "-n", "nginx_enable").Times(1).
				Return([]byte(""), []byte("sysrc: unknown variable 'nginx_enable'"), 1, nil)

			status, err := provider.Status(context.Background(), "nginx")
			Expect(err).ToNot(HaveOccurred())
			Expect(status.Ensure).To(Equal(model.ServiceEnsureStopped))
			Expect(status.Metadata.Running).To(BeFalse())
			Expect(status.Metadata.Enabled).To(BeFalse())
		})
	})

	Describe("Enable", func() {
		It("Should call sysrc with the correct variable assignment", func() {
			runner.EXPECT().Execute(gomock.Any(), "sysrc", "nginx_enable=YES").Times(1).
				Return([]byte(""), nil, 0, nil)

			err := provider.Enable(context.Background(), "nginx")
			Expect(err).ToNot(HaveOccurred())
		})

		It("Should use correct variable name for hyphenated services", func() {
			runner.EXPECT().Execute(gomock.Any(), "sysrc", "php_fpm_enable=YES").Times(1).
				Return([]byte(""), nil, 0, nil)

			err := provider.Enable(context.Background(), "php-fpm")
			Expect(err).ToNot(HaveOccurred())
		})

		It("Should propagate errors", func() {
			runner.EXPECT().Execute(gomock.Any(), "sysrc", "nginx_enable=YES").Times(1).
				Return(nil, nil, 0, fmt.Errorf("exec failed"))

			err := provider.Enable(context.Background(), "nginx")
			Expect(err).To(HaveOccurred())
		})
	})

	Describe("Disable", func() {
		It("Should call sysrc -x to remove the variable", func() {
			runner.EXPECT().Execute(gomock.Any(), "sysrc", "-x", "nginx_enable").Times(1).
				Return([]byte(""), nil, 0, nil)

			err := provider.Disable(context.Background(), "nginx")
			Expect(err).ToNot(HaveOccurred())
		})

		It("Should use correct variable name for hyphenated services", func() {
			runner.EXPECT().Execute(gomock.Any(), "sysrc", "-x", "php_fpm_enable").Times(1).
				Return([]byte(""), nil, 0, nil)

			err := provider.Disable(context.Background(), "php-fpm")
			Expect(err).ToNot(HaveOccurred())
		})

		It("Should propagate errors", func() {
			runner.EXPECT().Execute(gomock.Any(), "sysrc", "-x", "nginx_enable").Times(1).
				Return(nil, nil, 0, fmt.Errorf("exec failed"))

			err := provider.Disable(context.Background(), "nginx")
			Expect(err).To(HaveOccurred())
		})
	})

	Describe("Start", func() {
		It("Should call service start and confirm running via status poll", func() {
			runner.EXPECT().Execute(gomock.Any(), "service", "nginx", "start").Times(1).
				Return([]byte(""), nil, 0, nil)
			// waitForRunning polls status; service is up on first check
			runner.EXPECT().Execute(gomock.Any(), "service", "nginx", "status").Times(1).
				Return([]byte("nginx is running as pid 1234.\n"), nil, 0, nil)

			err := provider.Start(context.Background(), "nginx")
			Expect(err).ToNot(HaveOccurred())
		})

		It("Should retry status poll if service is not immediately running", func() {
			runner.EXPECT().Execute(gomock.Any(), "service", "nginx", "start").Times(1).
				Return([]byte(""), nil, 0, nil)
			// First status check: not yet running
			runner.EXPECT().Execute(gomock.Any(), "service", "nginx", "status").Times(1).
				Return([]byte("nginx is not running.\n"), nil, 1, nil)
			// Second status check: now running
			runner.EXPECT().Execute(gomock.Any(), "service", "nginx", "status").Times(1).
				Return([]byte("nginx is running as pid 1234.\n"), nil, 0, nil)

			err := provider.Start(context.Background(), "nginx")
			Expect(err).ToNot(HaveOccurred())
		})

		It("Should return error on non-zero exit from service start", func() {
			runner.EXPECT().Execute(gomock.Any(), "service", "nginx", "start").Times(1).
				Return(nil, []byte("nginx: not found"), 1, nil)

			err := provider.Start(context.Background(), "nginx")
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("failed to start service"))
		})

		It("Should return error if service never reaches running state", func() {
			runner.EXPECT().Execute(gomock.Any(), "service", "nginx", "start").Times(1).
				Return([]byte(""), nil, 0, nil)

			// Override the timeout to something tiny so the test doesn't take 10s
			origTimeout := startPollTimeout
			origInterval := startPollInterval
			startPollTimeout = 600 * time.Millisecond
			startPollInterval = 200 * time.Millisecond
			defer func() {
				startPollTimeout = origTimeout
				startPollInterval = origInterval
			}()

			runner.EXPECT().Execute(gomock.Any(), "service", "nginx", "status").AnyTimes().
				Return([]byte("nginx is not running.\n"), nil, 1, nil)

			err := provider.Start(context.Background(), "nginx")
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("did not reach running state"))
		})

		It("Should propagate runner errors from service start", func() {
			runner.EXPECT().Execute(gomock.Any(), "service", "nginx", "start").Times(1).
				Return(nil, nil, 0, fmt.Errorf("exec failed"))

			err := provider.Start(context.Background(), "nginx")
			Expect(err).To(HaveOccurred())
		})
	})

	Describe("Stop", func() {
		It("Should call service stop", func() {
			runner.EXPECT().Execute(gomock.Any(), "service", "nginx", "stop").Times(1).
				Return([]byte(""), nil, 0, nil)

			err := provider.Stop(context.Background(), "nginx")
			Expect(err).ToNot(HaveOccurred())
		})

		It("Should return error on non-zero exit", func() {
			runner.EXPECT().Execute(gomock.Any(), "service", "nginx", "stop").Times(1).
				Return(nil, []byte("nginx: not found"), 1, nil)

			err := provider.Stop(context.Background(), "nginx")
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("failed to stop service"))
		})

		It("Should propagate runner errors", func() {
			runner.EXPECT().Execute(gomock.Any(), "service", "nginx", "stop").Times(1).
				Return(nil, nil, 0, fmt.Errorf("exec failed"))

			err := provider.Stop(context.Background(), "nginx")
			Expect(err).To(HaveOccurred())
		})
	})

	Describe("Restart", func() {
		It("Should call service restart and confirm running via status poll", func() {
			runner.EXPECT().Execute(gomock.Any(), "service", "nginx", "restart").Times(1).
				Return([]byte(""), nil, 0, nil)
			runner.EXPECT().Execute(gomock.Any(), "service", "nginx", "status").Times(1).
				Return([]byte("nginx is running as pid 5678.\n"), nil, 0, nil)

			err := provider.Restart(context.Background(), "nginx")
			Expect(err).ToNot(HaveOccurred())
		})

		It("Should return error on non-zero exit from service restart", func() {
			runner.EXPECT().Execute(gomock.Any(), "service", "nginx", "restart").Times(1).
				Return(nil, []byte("nginx: not found"), 1, nil)

			err := provider.Restart(context.Background(), "nginx")
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("failed to restart service"))
		})

		It("Should propagate runner errors from service restart", func() {
			runner.EXPECT().Execute(gomock.Any(), "service", "nginx", "restart").Times(1).
				Return(nil, nil, 0, fmt.Errorf("exec failed"))

			err := provider.Restart(context.Background(), "nginx")
			Expect(err).To(HaveOccurred())
		})
	})
})
