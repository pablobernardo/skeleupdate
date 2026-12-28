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
