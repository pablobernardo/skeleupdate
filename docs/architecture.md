# Discovery and verified download

`Check` compares the installed version with the highest stable tag and, for
an upgrade, verifies the requested asset is listed. In v0.2.0, `Download`
checks SHA-256 for an exact tag; `DownloadAuthenticated` also requires a
valid Minisign signature and matching release identity. The consumer owns scheduling,
presentation, the decision to download and any use of the returned file.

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

## From Download to a verified temporary file

1. The adapter looks up the exact stable tag and matches unique uploaded
   artifact and checksum assets. Metadata is bounded to 2 MiB with no
   redirects.
2. The adapter requests each asset by its ID. Asset bytes can redirect up to
   three times, only to the HTTPS distribution host
   `release-assets.githubusercontent.com`. It bounds and closes responses
   and verifies the byte counts against metadata.
3. The root package validates all checksum records before requesting
   artifact bytes. It streams the artifact into an exclusively created,
   private temporary file, hashing as it writes. File names from GitHub
   never determine the local path.
4. Only a matching digest and successful close transfer ownership to the
   caller. Failure returns no artifact and attempts cleanup; a cleanup
   failure is reported alongside the original error.

## Authenticated download

[DownloadAuthenticated](../authenticated.go) uses the same deadline, checksum
parser, streaming and file handoff as Download. It selects a different manifest
lookup before any temporary file is created:

1. Resolve three distinct uploaded asset IDs in one exact-tag lookup. Fetch
   the bounded signature and manifest, never the main archive first.
2. [The internal verifier](../internal/authenticity/verify.go) restricts the
   signature profile and uses `aead.dev/minisign` to verify the exact bytes
   and trusted comment. The untrusted comment has no authority.
3. Compare the authenticated identity literally with the configured repository,
   product and tag. Feed the same manifest bytes to the checksum parser.
   Only successful handoff produces a nonzero opaque authenticated result.

All calls leave GitHub metadata untrusted. See the [security boundary](../SECURITY.md).
