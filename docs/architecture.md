# How discovery works

SkeleUpdate answers two questions: how does the installed version compare
with the highest stable tag, and, for an upgrade, is the requested asset
listed? The consumer supplies the version and platform-specific naming rule.
It owns scheduling, presentation and any action taken after discovery.

## Package boundary

Consumers import only `github.com/pablobernardo/skeleupdate`.
The root package depends on [internal/github](../internal/github/releases.go),
never the reverse. The adapter owns the GitHub wire format and HTTP requests.
The root uses its decoded release data directly, keeping JSON out of selection
without a second release model or a provider interface.

## From Check to Result

1. [Check](../check.go) checks the context, validates repository path segments,
   requires an asset selector and rejects invalid installed versions before I/O.
2. The adapter builds requests against the public GitHub API. It uses pagination
   headers as signals, never as request destinations. A full page without a
   terminal indication triggers another request within the [limits](../README.md#selection-and-limits).
3. The adapter rejects oversized pages, malformed JSON and missing required
   release or asset fields. It maps HTTP 429 and rate-limited 403 responses to
   the public rate-limit error without exposing the diagnostic body.
4. [Selection](../selection.go) compares eligible versions using
   `golang.org/x/mod/semver`. It keeps the original tag for asset naming:
   normalizing a tag for comparison must not change the expected filename.
5. The caller receives a [typed result or an error](../README.md#interpret-the-result),
   never a recommendation based on a failed page.

Treat release metadata as untrusted even after validation. See the
[security boundary](../SECURITY.md).
