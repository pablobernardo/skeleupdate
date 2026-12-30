package release_test

import (
	"testing"

	"github.com/pablobernardo/skeleupdate/release"
)

func TestTrustedComment(t *testing.T) {
	for _, tt := range []struct {
		name     string
		identity release.Identity
		want     string
	}{
		{
			name:     "historical signed fixture identity",
			identity: release.Identity{Owner: "example", Repository: "tools", Product: "demo", Tag: "v1.2.3"},
			want:     "skeleupdate-v1 github.com/example/tools demo v1.2.3",
		},
		{
			name:     "exact spelling including build metadata",
			identity: release.Identity{Owner: "Example-Org", Repository: "Tools.Repo_2", Product: "Demo_2", Tag: "v1.2.3+Build-RC.007"},
			want:     "skeleupdate-v1 github.com/Example-Org/Tools.Repo_2 Demo_2 v1.2.3+Build-RC.007",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := release.TrustedComment(tt.identity)
			if err != nil || got != tt.want {
				t.Fatalf("TrustedComment = %q, %v; want %q, nil", got, err, tt.want)
			}
		})
	}
}

func TestTrustedCommentRejectsInvalidIdentity(t *testing.T) {
	for _, tt := range []struct {
		name, owner, repository, product, tag string
	}{
		{name: "zero identity"},
		{"missing owner", "", "tools", "demo", "v1.2.3"},
		{"missing repository", "example", "", "demo", "v1.2.3"},
		{"missing product", "example", "tools", "", "v1.2.3"},
		{"missing tag", "example", "tools", "demo", ""},
		{"owner path separator", "example/org", "tools", "demo", "v1.2.3"},
		{"repository path separator", "example", `tools\repo`, "demo", "v1.2.3"},
		{"space in product", "example", "tools", "demo extra", "v1.2.3"},
		{"dot segment", "example", ".", "demo", "v1.2.3"},
		{"parent segment", "example", "tools", "..", "v1.2.3"},
		{"non-ASCII owner", "exämple", "tools", "demo", "v1.2.3"},
		{"newline in product", "example", "tools", "demo\nextra", "v1.2.3"},
		{"unprefixed tag", "example", "tools", "demo", "1.2.3"},
		{"uppercase prefix", "example", "tools", "demo", "V1.2.3"},
		{"major-only tag", "example", "tools", "demo", "v1"},
		{"major-minor tag", "example", "tools", "demo", "v1.2"},
		{"prerelease tag", "example", "tools", "demo", "v1.2.3-rc.1+Build.7"},
		{"leading zero in core", "example", "tools", "demo", "v1.02.3"},
		{"empty build metadata", "example", "tools", "demo", "v1.2.3+"},
		{"tag with trailing whitespace", "example", "tools", "demo", "v1.2.3\t"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := release.TrustedComment(release.Identity{
				Owner: tt.owner, Repository: tt.repository, Product: tt.product, Tag: tt.tag,
			})
			if err == nil || got != "" {
				t.Fatalf("TrustedComment = %q, %v; want empty comment and non-nil error", got, err)
			}
		})
	}
}
