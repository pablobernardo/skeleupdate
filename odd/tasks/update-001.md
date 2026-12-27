# UPDATE-001 — GitHub release discovery

[Task index](README.md) · **Completed**

## Decisions

- Target Go 1.27.5 with a local toolchain in development and CI. License the
  module under MIT and version it independently of its consumers.
- Expose `Check(ctx, Config) (Result, error)`. Use `UpToDate`, `UpdateAvailable`
  and `Ahead`; reserve zero for an invalid result. Consumers own presentation.
- Compare full versions with `golang.org/x/mod/semver`. Accept an optional
  leading `v` and installed prereleases. Reject non-comparable builds such as
  `dev` before making a request.
- Choose the highest stable release by SemVer, not publication date. Ignore
  drafts, prereleases and invalid tags. Build metadata does not break ties.
  Distinct releases tied for an upgrade return `ErrAmbiguousRelease`.
- Only for an upgrade, pass the original tag to `AssetName` and require exactly
  one uploaded asset with that name. Never fall back to an older release.
- Query public GitHub Releases with a shared ten-second deadline, at most
  five pages of 100 releases and 2 MiB per page. Reject redirects and
  incomplete listings. Never follow URLs supplied in pagination headers.
- Recognize secondary rate limits even without `Retry-After` or exhausted
  primary quota. Limit diagnostic JSON to 16 KiB and never expose its contents.
- Keep ordinary tests offline. Validate SkeleFoo on macOS ARM64 in an isolated
  worktree with an external Go workspace, not a permanent local dependency.
- Limit discovery to metadata. Downloading, authenticating, installing and
  recovering artifacts are outside this task.
