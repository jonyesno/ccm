// Copyright (c) 2026, R.I. Pienaar and the Choria Project contributors
//
// SPDX-License-Identifier: Apache-2.0

package pkg

import (
	"context"
	"os"
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"go.uber.org/mock/gomock"

	"github.com/choria-io/ccm/model"
	"github.com/choria-io/ccm/model/modelmocks"
)

func TestPkgProvider(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Resources/Package/Pkg")
}

var _ = Describe("Pkg Provider", func() {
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

		provider, err = NewPkgProvider(logger, runner)
		Expect(err).ToNot(HaveOccurred())
	})

	AfterEach(func() {
		mockctl.Finish()
	})

	Describe("Name", func() {
		It("Should return pkg", func() {
			Expect(provider.Name()).To(Equal("pkg"))
		})
	})

	Describe("parseQueryOutput", func() {
		It("Should parse valid output into name, version, arch", func() {
			name, version, arch, err := parseQueryOutput("nginx 1.24.0_1,3 FreeBSD:15:aarch64")
			Expect(err).ToNot(HaveOccurred())
			Expect(name).To(Equal("nginx"))
			Expect(version).To(Equal("1.24.0_1,3"))
			Expect(arch).To(Equal("FreeBSD:15:aarch64"))
		})

		It("Should error on unexpected field count", func() {
			_, _, _, err := parseQueryOutput("nginx 1.24.0_1,3")
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("want 3 fields"))
		})

		It("Should error on empty output", func() {
			_, _, _, err := parseQueryOutput("")
			Expect(err).To(HaveOccurred())
		})
	})

	Describe("Status", func() {
		It("Should return installed state for a present package", func() {
			// First call: pkg info -e (exit 0 = installed)
			runner.EXPECT().Execute(gomock.Any(), "pkg", "info", "-e", "nginx").Times(1).
				Return(nil, nil, 0, nil)

			// Second call: pkg query "%n %v %q" nginx
			runner.EXPECT().Execute(gomock.Any(), "pkg", "query", "%n %v %q", "nginx").Times(1).
				DoAndReturn(func(_ context.Context, _ string, _ ...string) ([]byte, []byte, int, error) {
					stdout, err := os.ReadFile("testdata/pkg_query_installed.txt")
					Expect(err).ToNot(HaveOccurred())
					return stdout, nil, 0, nil
				})

			res, err := provider.Status(context.Background(), "nginx")
			Expect(err).ToNot(HaveOccurred())
			Expect(res).ToNot(BeNil())
			Expect(res.Metadata.Name).To(Equal("nginx"))
			Expect(res.Metadata.Version).To(Equal("1.24.0_1,3"))
			Expect(res.Metadata.Arch).To(Equal("FreeBSD:15:aarch64"))
			Expect(res.Metadata.Provider).To(Equal("pkg"))
			Expect(res.Ensure).To(Equal("1.24.0_1,3"))
		})

		It("Should return absent state for a missing package", func() {
			// pkg info -e exits 70 when package is not installed
			runner.EXPECT().Execute(gomock.Any(), "pkg", "info", "-e", "nonexistent-pkg").Times(1).
				Return(nil, nil, 70, nil)

			res, err := provider.Status(context.Background(), "nonexistent-pkg")
			Expect(err).ToNot(HaveOccurred())
			Expect(res).ToNot(BeNil())
			Expect(res.Metadata.Name).To(Equal("nonexistent-pkg"))
			Expect(res.Metadata.Version).To(Equal("absent"))
			Expect(res.Metadata.Provider).To(Equal("pkg"))
			Expect(res.Ensure).To(Equal(model.EnsureAbsent))
		})

		It("Should return error when pkg query output cannot be parsed", func() {
			runner.EXPECT().Execute(gomock.Any(), "pkg", "info", "-e", "nginx").Times(1).
				Return(nil, nil, 0, nil)

			runner.EXPECT().Execute(gomock.Any(), "pkg", "query", "%n %v %q", "nginx").Times(1).
				Return([]byte("bad output"), nil, 0, nil)

			_, err := provider.Status(context.Background(), "nginx")
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("failed to parse pkg query output"))
		})
	})

	Describe("Install", func() {
		It("Should install with ensure present", func() {
			runner.EXPECT().Execute(gomock.Any(), "pkg", "install", "-y", "nginx").Times(1).
				DoAndReturn(func(_ context.Context, _ string, _ ...string) ([]byte, []byte, int, error) {
					stdout, err := os.ReadFile("testdata/pkg_install_success.txt")
					Expect(err).ToNot(HaveOccurred())
					return stdout, nil, 0, nil
				})

			err := provider.Install(context.Background(), "nginx", model.EnsurePresent)
			Expect(err).ToNot(HaveOccurred())
		})

		It("Should install a specific version", func() {
			runner.EXPECT().Execute(gomock.Any(), "pkg", "install", "-y", "nginx-1.24.0_1,3").Times(1).
				DoAndReturn(func(_ context.Context, _ string, _ ...string) ([]byte, []byte, int, error) {
					stdout, err := os.ReadFile("testdata/pkg_install_success.txt")
					Expect(err).ToNot(HaveOccurred())
					return stdout, nil, 0, nil
				})

			err := provider.Install(context.Background(), "nginx", "1.24.0_1,3")
			Expect(err).ToNot(HaveOccurred())
		})

		It("Should install the latest version by querying rquery first", func() {
			// First call: pkg rquery for latest version
			runner.EXPECT().Execute(gomock.Any(), "pkg", "rquery", "%v", "nginx").Times(1).
				DoAndReturn(func(_ context.Context, _ string, _ ...string) ([]byte, []byte, int, error) {
					stdout, err := os.ReadFile("testdata/pkg_rquery_version.txt")
					Expect(err).ToNot(HaveOccurred())
					return stdout, nil, 0, nil
				})

			// Second call: pkg install with the resolved version
			runner.EXPECT().Execute(gomock.Any(), "pkg", "install", "-y", "nginx-1.26.2,3").Times(1).
				DoAndReturn(func(_ context.Context, _ string, _ ...string) ([]byte, []byte, int, error) {
					stdout, err := os.ReadFile("testdata/pkg_install_success.txt")
					Expect(err).ToNot(HaveOccurred())
					return stdout, nil, 0, nil
				})

			err := provider.Install(context.Background(), "nginx", model.PackageEnsureLatest)
			Expect(err).ToNot(HaveOccurred())
		})

		It("Should return error when package not found", func() {
			runner.EXPECT().Execute(gomock.Any(), "pkg", "install", "-y", "nonexistent-pkg").Times(1).
				DoAndReturn(func(_ context.Context, _ string, _ ...string) ([]byte, []byte, int, error) {
					stdout, err := os.ReadFile("testdata/pkg_install_fail_stdout.txt")
					Expect(err).ToNot(HaveOccurred())
					stderr, err := os.ReadFile("testdata/pkg_install_fail_stderr.txt")
					Expect(err).ToNot(HaveOccurred())
					return stdout, stderr, 1, nil
				})

			err := provider.Install(context.Background(), "nonexistent-pkg", model.EnsurePresent)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("failed to install package"))
			Expect(err.Error()).To(ContainSubstring("pkg exited 1"))
		})

		It("Should return error when rquery fails for latest", func() {
			runner.EXPECT().Execute(gomock.Any(), "pkg", "rquery", "%v", "nonexistent-pkg").Times(1).
				Return([]byte(""), []byte(""), 1, nil)

			err := provider.Install(context.Background(), "nonexistent-pkg", model.PackageEnsureLatest)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("could not determine latest available version"))
		})
	})

	Describe("Uninstall", func() {
		It("Should uninstall a package successfully", func() {
			runner.EXPECT().Execute(gomock.Any(), "pkg", "delete", "-y", "nginx").Times(1).
				DoAndReturn(func(_ context.Context, _ string, _ ...string) ([]byte, []byte, int, error) {
					stdout, err := os.ReadFile("testdata/pkg_delete_success.txt")
					Expect(err).ToNot(HaveOccurred())
					return stdout, nil, 0, nil
				})

			err := provider.Uninstall(context.Background(), "nginx")
			Expect(err).ToNot(HaveOccurred())
		})

		It("Should return error with stderr when uninstall fails", func() {
			runner.EXPECT().Execute(gomock.Any(), "pkg", "delete", "-y", "nonexistent-pkg").Times(1).
				DoAndReturn(func(_ context.Context, _ string, _ ...string) ([]byte, []byte, int, error) {
					stderr, err := os.ReadFile("testdata/pkg_delete_fail_stderr.txt")
					Expect(err).ToNot(HaveOccurred())
					return nil, stderr, 1, nil
				})

			err := provider.Uninstall(context.Background(), "nonexistent-pkg")
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("failed to uninstall nonexistent-pkg"))
			Expect(err.Error()).To(ContainSubstring("No packages matched"))
		})
	})

	Describe("Upgrade", func() {
		It("Should delegate to Install", func() {
			runner.EXPECT().Execute(gomock.Any(), "pkg", "install", "-y", "nginx-1.26.2,3").Times(1).
				Return([]byte(""), nil, 0, nil)

			err := provider.Upgrade(context.Background(), "nginx", "1.26.2,3")
			Expect(err).ToNot(HaveOccurred())
		})
	})

	Describe("Downgrade", func() {
		It("Should return a clear error", func() {
			err := provider.Downgrade(context.Background(), "nginx", "1.22.0")
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("downgrade of \"nginx\" is not supported by the pkg provider"))
		})
	})

	Describe("VersionCmp", func() {
		It("Should compare plain version strings correctly", func() {
			cmp, err := provider.VersionCmp("1.0", "2.0", false)
			Expect(err).ToNot(HaveOccurred())
			Expect(cmp).To(Equal(-1))

			cmp, err = provider.VersionCmp("2.0", "1.0", false)
			Expect(err).ToNot(HaveOccurred())
			Expect(cmp).To(Equal(1))

			cmp, err = provider.VersionCmp("1.0", "1.0", false)
			Expect(err).ToNot(HaveOccurred())
			Expect(cmp).To(Equal(0))
		})

		It("Should compare versions with port revision suffixes", func() {
			// 1.24.0_1 < 1.24.0_2 (port revision bump)
			cmp, err := provider.VersionCmp("1.24.0_1", "1.24.0_2", false)
			Expect(err).ToNot(HaveOccurred())
			Expect(cmp).To(Equal(-1))
		})
	})
})
