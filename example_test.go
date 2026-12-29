package skeleupdate_test

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/pablobernardo/skeleupdate"
)

func ExampleCheck() {
	result, err := skeleupdate.Check(context.Background(), skeleupdate.Config{
		Owner:          "pablobernardo",
		Repository:     "skelefoo",
		CurrentVersion: "v0.1.0",
		AssetName: func(tag string) string {
			return "skelefoo_" + tag + "_darwin_arm64.tar.gz"
		},
	})
	if errors.Is(err, skeleupdate.ErrRateLimited) {
		fmt.Println("GitHub rate limit reached; check again later")
		return
	}
	if err != nil {
		fmt.Println(err)
		return
	}
	switch result.Status {
	case skeleupdate.UpdateAvailable:
		fmt.Println("Update available:", result.LatestVersion, result.AssetName)
	case skeleupdate.UpToDate:
		fmt.Println("Up to date:", result.CurrentVersion)
	case skeleupdate.Ahead:
		fmt.Println("Installed version is ahead of", result.LatestVersion)
	}
}

func ExampleDownload() {
	// In an update flow, use LatestVersion and AssetName from a successful Check.
	artifact, err := skeleupdate.Download(context.Background(), skeleupdate.DownloadConfig{
		Owner:      "pablobernardo",
		Repository: "skelefoo",
		Tag:        "v0.2.0",
		AssetName:  "skelefoo_v0.2.0_darwin_arm64.tar.gz",
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	defer os.Remove(artifact.Path)
	fmt.Printf("Verified %d bytes against SHA-256 %s\n", artifact.Size, artifact.SHA256)
}

func ExampleDownloadAuthenticated() {
	// Supply the independently pinned public line, not a key from the release.
	key := os.Getenv("PINNED_PUBLIC_KEY")
	result, err := skeleupdate.DownloadAuthenticated(context.Background(), skeleupdate.AuthenticatedDownloadConfig{
		DownloadConfig: skeleupdate.DownloadConfig{
			Owner: "example", Repository: "tools", Tag: "v1.2.3", AssetName: "archive.tar.gz",
		},
		Product: "demo", PublicKey: key,
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	file := result.Artifact()
	defer os.Remove(file.Path)
	fmt.Printf("Authenticated %d bytes with SHA-256 %s\n", file.Size, file.SHA256)
}

func ExampleInspectForUpdate() {
	cfg := exampleInstallConfig().InspectConfig
	info, compatible, err := skeleupdate.InspectForUpdate(cfg)
	if err != nil {
		fmt.Println("Could not inspect:", err)
		return
	}
	fmt.Printf("Status: %v; confirmed: %q; retained: %q\n", info.Status, info.ActiveTag, info.PreviousTag)
	fmt.Println("Administratively compatible with a managed update:", compatible)
	// This is a report, not approval to mutate. Compatibility does not
	// authenticate the installation, mean Install is available on this
	// platform, or guarantee that Install will succeed.
}

func ExampleFindUpdate() {
	cfg := exampleInstallConfig()
	tag, err := skeleupdate.FindUpdate(context.Background(), skeleupdate.Config{
		Owner: cfg.Owner, Repository: cfg.Repository, CurrentVersion: "v1.2.2",
		AssetName: func(tag string) string { return cfg.AssetName(tag, "darwin_arm64") },
	})
	switch {
	case errors.Is(err, skeleupdate.ErrIncompleteDiscovery):
		fmt.Println("Could not establish availability:", err)
	case err != nil:
		fmt.Println(err)
	case tag == "":
		fmt.Println("No newer release with this asset")
	default:
		fmt.Println("Candidate for compatibility checks and approval:", tag)
	}
}

func ExampleUpdate() {
	cfg := exampleInstallConfig()
	// These exact tags were approved separately, not inferred from discovery.
	const from, to = "v1.2.2", "v1.2.3"
	err := skeleupdate.Update(context.Background(), cfg, from, to)
	if err != nil {
		info, inspectErr := skeleupdate.InspectInstallation(cfg.InspectConfig)
		fmt.Printf("Update failed: %v; inspect: %+v (%v)\n", err, info, inspectErr)
		if errors.Is(err, skeleupdate.ErrActiveChanged) {
			fmt.Println("Request fresh approval before updating")
		}
	}
}

func ExampleInstall() {
	ctx := context.Background()
	cfg := exampleInstallConfig()
	status, err := skeleupdate.Inspect(cfg.InspectConfig)
	if err != nil {
		fmt.Println(err)
		return
	}
	switch status {
	case skeleupdate.Absent, skeleupdate.Managed:
		// Use the original tag chosen by your local release policy.
		err = skeleupdate.Install(ctx, cfg, "v1.2.3")
	case skeleupdate.RecoveryRequired:
		// Reuse the same policy; Recover verifies the retained archive offline.
		err = skeleupdate.Recover(ctx, cfg)
	default:
		fmt.Println("Installation layout needs investigation")
		return
	}
	if err != nil {
		// The old version is not necessarily still active. Inspect before
		// considering another operation; do not delete evidence to retry.
		status, inspectErr := skeleupdate.Inspect(cfg.InspectConfig)
		fmt.Printf("Operation failed: %v; inspect: %v (%v)\n", err, status, inspectErr)
	}
}

func ExampleRollback() {
	ctx := context.Background()
	cfg := exampleInstallConfig()
	info, err := skeleupdate.InspectInstallation(cfg.InspectConfig)
	if err != nil {
		fmt.Println(err)
		return
	}
	if info.Status != skeleupdate.Managed || info.PreviousTag == "" {
		fmt.Println("No confirmed rollback pair")
		return
	}
	fmt.Printf("Rollback candidate: %s to %s\n", info.ActiveTag, info.PreviousTag)

	// These stand for tags explicitly approved by your application or
	// operator after checking data compatibility, not just tags observed
	// by inspection. Never silently approve a new pair after a refusal.
	const approvedFrom, approvedTo = "v1.2.3", "v1.2.2"
	if info.ActiveTag != approvedFrom || info.PreviousTag != approvedTo {
		fmt.Println("The observed pair is not approved")
		return
	}
	if err := skeleupdate.Rollback(ctx, cfg, approvedFrom, approvedTo); err != nil {
		// The exchange may already be visible. Check before taking action.
		after, inspectErr := skeleupdate.InspectInstallation(cfg.InspectConfig)
		fmt.Printf("Rollback failed: %v; inspect: %+v (%v)\n", err, after, inspectErr)
	}
}

func exampleInstallConfig() skeleupdate.InstallConfig {
	// Use trusted paths on the same local APFS volume and provision the
	// direct parent directories first, as the ordinary user running this code.
	return skeleupdate.InstallConfig{
		InspectConfig: skeleupdate.InspectConfig{
			Product:    "demo",
			Executable: "demo",
			Home:       "/Users/example/apps/demo",
			Launcher:   "/Users/example/bin/demo",
		},
		Owner:      "example",
		Repository: "tools",
		PublicKey:  "INDEPENDENTLY_PINNED_MINISIGN_PUBLIC_KEY",
		AssetName: func(tag, platform string) string {
			return "demo_" + tag + "_" + platform + ".tar.gz"
		},
		Notices: []string{"LICENSE"},
	}
}
