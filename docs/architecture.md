# Discovery, verified download and managed installation

`Check` compares the installed version with the highest stable tag and, for
an upgrade, verifies the requested asset is listed. In v0.2.0, `Download`
checks SHA-256 for an exact tag; `DownloadAuthenticated` also requires a
valid Minisign signature and matching release identity. The consumer owns scheduling,
presentation, the decision to download and any use of the returned file.

## Package boundary

The module exposes two packages: `github.com/pablobernardo/skeleupdate`
for discovery, acquisition and managed installation, and
`github.com/pablobernardo/skeleupdate/release` for the offline distribution
contract. The root retains its public API and error bindings.

Direct imports within the module, across build targets:

| Package | Imports |
| --- | --- |
| Root (`skeleupdate`) | `internal/discovery`, `internal/download`, `internal/install`, `internal/release` |
| `release` | `internal/authenticity`, `internal/release` |
| `internal/discovery` | `internal/github`, `internal/release` |
| `internal/download` | `internal/authenticity`, `internal/github`, `internal/release` |
| `internal/install` | `internal/archive`, `internal/authenticity`, `internal/download`, `internal/release` |
| `internal/archive` | `internal/release` |
| `internal/github` | `internal/authenticity`, `internal/release` |
| `internal/authenticity`, `internal/release`, `internal/testfixture` | None |

Only tests import `internal/testfixture`. Private
[workspace](../internal/install/workspace_darwin_arm64_test.go) and
[publication lock](../internal/install/lock_darwin_arm64_test.go) tests live
with the engine; [public rollback refusals](../rollback_darwin_arm64_test.go)
and [installation crash recovery](../install_crash_darwin_arm64_test.go)
remain at the root.

[internal/discovery](../internal/discovery/discovery.go) validates inputs,
orchestrates lookups and selects versions using decoded releases from
[internal/github](../internal/github/releases.go). The GitHub adapter owns
the wire format and HTTP requests, using shared limits for downloads.
Discovery does not copy the public configuration or release model.

[internal/download](../internal/download/download.go) owns acquisition:
the shared deadline and no-replay transport, manifest lookup and verification,
artifact streaming, and temporary-file ownership and cleanup. The root passes
release coordinates and limits, optional trust, and public error bindings; it
converts the result to the public artifact type. The GitHub client captures
the rate-limit binding when it is created; other bindings are read when
classifying failures.

[internal/release](../internal/release/rules.go) supplies full SemVer and
segment validation, the distribution basename rule, the checksum parser, and
the 64 KiB manifest limit. Acquisition maps parse failures to public errors
using the same helper as offline installation verification.

[internal/archive](../internal/archive/archive.go) validates payload names
using those same segment rules and parses bounded gzip/USTAR snapshots without
filesystem access. Staging and offline reauthorization share this parser.
[internal/install](../internal/install) coordinates release authentication for
preparation and offline reauthorization using the shared verifier. It owns
physical inspection, workspace and permission checks (including ACLs),
extraction, Mach-O validation, evidence I/O, and the installation workflow
from locked preparation and publication through activation, recovery and
rollback. The root supplies the consumer policy and public error bindings.
The [Darwin ARM64 entry points](../install_darwin_arm64.go) require cgo and
exclude iOS. The [transaction adapters](../publish_darwin_arm64.go) retain
Darwin ARM64 file selection without those extra constraints. Separately,
[record inspection](../installation.go) is selected on Darwin and Linux;
the [public inspection functions](../inspect.go) provide the fallback on
other platforms.

## From Check to Result

1. [Check](../check.go) delegates to discovery, which checks the context,
   validates repository path segments, requires an asset selector and rejects
   invalid installed versions before I/O.
2. The adapter builds requests against the public GitHub API. It uses pagination
   headers as signals, never as request destinations. A full page without a
   terminal indication triggers another request within the [limits](../README.md#selection-and-limits).
3. The adapter rejects oversized pages, malformed JSON and missing required
   release or asset fields. It maps HTTP 429 and rate-limited 403 responses to
   the public rate-limit error without exposing the diagnostic body.
4. [Selection](../internal/discovery/selection.go) compares eligible versions using
   `golang.org/x/mod/semver`. It keeps the original tag for asset naming:
   normalizing a tag for comparison must not change the expected filename.
5. The caller receives a [typed result or an error](../README.md#interpret-the-result),
   never a recommendation based on a failed page.

## From FindUpdate to an exact candidate

[FindUpdate](../check.go) uses the same discovery validation and stable
SemVer ranking as Check. It examines strictly newer candidates in descending
order. The adapter lists assets by release ID, not by following remote URLs. It checks
all pages for a unique uploaded name. A full page without terminal links
requires another request. Inconsistent links, overlapping pages and exhausted
budgets are not evidence of absence. GitHub does not provide a snapshot:
concurrent deletion may move an unseen entry onto an already read page.

Five requests and ten seconds cover both lists together. Unlike Check,
FindUpdate uses fresh HTTP/1 connections to avoid transparent GET replays.
Consumers decide compatibility and obtain approval before installation.

## From Download to a verified temporary file

1. The adapter looks up the exact stable tag and matches unique uploaded
   artifact and checksum assets. Metadata is bounded to 2 MiB with no
   redirects.
2. The adapter requests each asset by its ID. Asset bytes can redirect up to
   three times, only to the HTTPS distribution host
   `release-assets.githubusercontent.com`. It bounds and closes responses
   and verifies the byte counts against metadata.
3. Acquisition uses the shared parser to validate all checksum records before
   requesting artifact bytes. It streams the artifact into an exclusively created,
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
   and trusted comment. It then compares the authenticated identity literally
   with the configured owner, repository, product and tag. The untrusted
   comment has no authority.
3. Acquisition maps verification failure to `ErrAuthentication` through the
   same helper used for local acquisition and offline reauthorization. On
   authentication success, it provides the exact manifest and signature bytes
   only if installation preparation requested them, then validates the
   checksum records. Only successful file handoff produces a nonzero opaque
   authenticated result.

All calls leave GitHub metadata untrusted. See the [security boundary](../SECURITY.md).

## Offline distribution contract

The public [`release` package](../README.md#validate-release-materials-offline)
and the root package share internal parsing and verification code. Neither
public package imports the other.

| Rule | Historical root acquisition | Strict offline distribution |
| --- | --- | --- |
| Manifest | Validates all records and returns the digest for the requested basename. An empty manifest has no matching record. | Requires at least one record and returns all entries in order or none on error. |
| Names | The parser does not reserve the metadata basenames; acquisition has separate asset-selection rules. | Rejects any record named `SHA256SUMS` or `SHA256SUMS.minisig`. |
| Tag | Accepts a full stable SemVer with or without a lowercase `v`, preserving the original spelling. | Requires a full stable SemVer with a lowercase `v` for `Identity`. |

`ParseManifest` validates structure only. `VerifyManifest` bounds the supplied
inputs and verifies the original bytes and exact signed `skeleupdate-v1` identity
before parsing. The caller owns I/O, independently pinned trust, local artifact
hashing and filesystem policy. `TrustedComment` only formats the comment; an
external tool performs signing. The offline package does not download,
install or execute anything.

## Private preparation (internal only)

Installation stages an authenticated version before publication. Preparation
never executes the payload or changes the active installation.

1. Lock the installation and check layout and access before creating a private
   workspace on its volume. This path requires Darwin ARM64 with the cgo ACL
   bridge, an ordinary user, a local writable APFS volume with ownership
   enabled, and trusted, stable ancestors. It rejects extended ACLs, including inheritable entries, and
   does not repair permissions or ownership. Exclusion is cooperative, not
   protection against a hostile process running as the same user.
2. Authenticate the exact release into that workspace. Install uses the
   authenticated downloader; EnrollLocal reads bounded materials through an
   open source directory without HTTP. The consumer supplies the product,
   repository, pinned key, original tag and naming convention for
   `darwin_arm64`; neither the installation record nor the source supplies
   trust policy. The signed manifest must cover that exact basename. EnrollLocal
   checks the digest before writing the archive to the workspace. Both paths
   cap compressed input at 32 MiB.
3. Recheck the private archive bytes and extract only the expected executable
   and notices from bounded flat gzip USTAR into a separate private payload
   directory. Require a thin little-endian ARM64 Mach-O executable with an
   explicit macOS build-version command. This bounded header check does not
   verify that macOS will load or run the file.
4. Retain the evidence and reauthorize the staged tree before publication.
   Workspace cleanup runs under the lock on success and failure; cleanup
   errors are reported. The downloader retains its cancellation contract
   for blocked temporary-file setup.

### Installation evidence and offline reauthorization

The Darwin ARM64 installation preparation path stages a version in
a caller-owned private workspace. Local and remote acquisition share the
archive parser and retain evidence in a fixed `.skeleupdate-evidence` directory
(mode 0700) inside the unpublished version. It contains the original
`SHA256SUMS`, `SHA256SUMS.minisig`, and the same verified compressed bytes
used for extraction (`archive.tar.gz`), each mode 0600. The archive costs at
most 32 MiB per version, plus the bounded manifest and signature. Keeping
the archive avoids relying on unsigned hashes of extracted files. Public
downloads do not retain this evidence. After local enrollment publishes the
pending version, recovery needs no access to the original source directory.

The read-only reauthorization helper takes an open parent directory and
trusted consumer policy for the exact tag. It verifies the manifest
signature and identity, checks the exact Darwin ARM64 asset digest, parses
the retained archive under the same limits, and compares every executable
and notice byte with that archive. It checks exact layout and modes,
rejects symlinks, hardlinked files and extended ACLs, checks owner and APFS
volume, and checks the executable's Mach-O framing. It has no transport or
network fallback. A missing or contradictory entry is an error, not a cue
to repair the tree.

The caller supplies stable trusted ancestors and holds exclusion from
validation through any subsequent use. The caller owns workspace cleanup on
success and failure. Neither evidence helper executes or publishes files.

### Locked pending publication

The Darwin ARM64 publication transaction checks physical direct parents of
Home and Launcher for ordinary-user ownership, write access without group
or other writers, no extended ACLs, and one writable local APFS volume with
ownership enabled. The caller supplies stable trusted ancestors, including
those above the checked parents. The nonblocking Home-parent lock precedes
any occupancy decision; the Home inode lock precedes staging or publication
and stays held through the synchronous continuation and cleanup. Distinct
installations with the same direct Home parent contend for its lock, even
if their launchers and versions are unrelated. Exclusion is cooperative,
not protection from a hostile process running as the same user.

- Enrollment stages a complete private sibling Home with signed version
  evidence, the initial pending record and `current`. It publishes that inode
  with Darwin's exclusive rename and leaves Launcher absent. EnrollLocal
  requires both Home and Launcher to be absent and never takes the update path.
- Update requires a confirmed, bound schema 2 installation, reauthorizes
  the active and any retained previous version offline, and requires a
  strictly newer stable tag and a vacant destination. It syncs the staged
  version, rechecks vacancy, and persists the bounded pending record by atomic
  replacement before exclusively publishing the version. A collision observed
  before intent leaves the confirmed record unchanged. A collision after
  intent fails the exclusive rename and leaves the pending record and the
  foreign entry intact. Publication leaves `current`, Launcher, and all
  existing version and user data in place.

Record writes sync the new file and its directory. Publication syncs the
prepared files and relevant directories and reports sync failures; it makes
no power-loss durability guarantee. Once a record or version becomes visible,
a subsequent failure does not roll it back. Only scratch owned by this attempt
is cleaned up; other staging and unregistered versions are not adopted or
pruned. No file is executed.

### Locked activation and reconciliation

[Install, Update and Recover](../README.md#install-and-recover-a-managed-installation)
and [EnrollLocal](../README.md#enroll-from-local-release-materials) use the
same consumer policy: inspection layout, repository, key, asset selector,
notice names and size limit. Install and Update activate in the locked
publication continuation; EnrollLocal publishes and activates inside one
locked enrollment operation. Extraction, evidence retention and activation
do not reopen the local source. Recover acquires the locks and invokes
activation in recovery mode; it does not stage or publish a version and never
calls the downloader.

Update first requires a confirmed managed installation with revalidated
evidence. Inside the publication lock it compares the exact active spelling
and requires a strictly newer stable destination before transfer. A changed
source is not consent for another pair. This is not a generation check.

The shared activation step validates the visible transition and reauthorizes
every registered version that must be present using trusted policy and
retained evidence, with no network access. For enrollment, it creates the
launcher exclusively; only
recovery accepts an existing exact link. For updates, it leaves the launcher
unchanged and atomically replaces `current` with a relative link. Recovery
also accepts `current` already pointing to the verified pending version and
syncs the relevant parent directories before confirming, even if this call
changed no links. Confirmation records pending as active and the previously
active version as previous. Only recovery can cancel a pending update whose
version is absent and whose links still select the old active version. A
validated confirmed installation is a no-op; ambiguity stops the transition.

Only after the confirmation is synced may the transaction retire the old
previous version's verified evidence directory. It removes only the three
known evidence files and that directory, never the version directory,
executable, notices, or other data. It does not search for stale evidence.
A crash before synced confirmation leaves the evidence untouched. A crash or
I/O error during retirement can leave some or all obsolete evidence behind.
A retirement error reports that activation was already confirmed and wraps
the underlying cause. Callers must inspect the layout after errors. A
subsequent confirmed no-op does not guess whether that evidence can be
removed. Activation and recovery do not execute files.

The public Rollback API delegates to the existing locked transaction, which
matches the exact consumer-approved confirmed and retained release tags
under lock. A missing or stale confirmed pair returns `ErrRollbackUnavailable`.
If the caller has set that variable to `nil`, the transaction returns a
non-nil layout error instead of authorizing a different pair.
The transaction reauthorizes both versions offline before writing a synced
rollback intent, then replaces `current` and syncs Home before
confirming the pair in reverse order. Rollback never retires either proof,
stages a payload, downloads, executes, or changes user data. Returning to the
now-retained version requires a new Rollback with explicit approval of the
reversed pair: Install requires a vacant destination and cannot overwrite it.
Install does not continue a rollback intent. Recover reauthorizes both
versions and cancels the intent if `current` is still at the source, or syncs
and confirms the exchange if it already points at the destination. A contradictory layout
or failed verification leaves the state untouched.

On APFS, the crash tests stop and kill the test binary while it holds real
installation locks. They check contention from the parent and then use
public Recover twice to check reconciliation and preservation, including
private staging, retained evidence and user data. The tests interrupt public
Install after staging and after synced update intent, both before publishing
the version. They interrupt Update after synced intent. Rollback is tested
both after synced intent and after atomically replacing `current`, before
confirmation. A separate concurrency
test holds one public Rollback inside evidence selection: an overlapping
request for the same pair cannot acquire the lock, and after the exchange
its retry is stale. Existing crash cases include the window after confirmation
but before retirement. A separate filesystem
fixture checks a failed retirement, not an interruption mid-unlink. This
is not proof of persistence after power loss, a kernel crash, or a storage
failure, nor does it test every point inside a filesystem call.

## Installation record and inspection

[InspectInstallation](../README.md#inspect-a-managed-installation) reads
legacy schema 1 and canonical schema 2. Inspect returns only its status.
Schema 2 binds the record to the supplied product, home, launcher, and
executable. The API reports the confirmed and retained tags, not the
effective selection of the exact `current` link. An initial pending
record has no confirmed tag. A pending update can be observed before
publication, after publication but before switching `current`, or after
switching but before confirmation. A rollback intent is coherent with
`current` on either registered side; both versions must be present. The
older canonical format rejects such an intent rather than ignoring it.
The locked transaction uses the same classification and record read.
Only initial publication permits a missing launcher. If the launcher is
absent and inspection cannot read or validate the record as initial
publication, the occupied home is inconsistent. An exact launcher does not
suppress record read errors. Inspection does not adopt staging or
reconcile these states.

Schema 2 carries no key, hash, or evidence path. Inspect neither reads
offline evidence nor authorizes action. The shared activation step requires
reauthorization before using retained versions, even when the layout is
structurally coherent. Authenticity alone is not freshness, and crash
recovery is not authorization to switch versions.

## Installation transaction boundary

[internal/install](../internal/install/installation_record.go) owns the private
record format, canonical reads, validation, transitions, and storage encoding
with a 4096-byte limit. [Layout classification](../internal/install/classify.go)
returns the same opaque record it checked. Public inspection maps the internal
status and record to the public result; the locked transaction uses that same
classification without another record read. Constructing or encoding a record
grants no write authority.

[Administrative reauthorization](../internal/install/reauthorize_darwin_arm64.go)
uses the versions directory already open in the transaction. The
[locked transaction](../internal/install/transaction_darwin_arm64.go) owns
the descriptors, lock order, rollback pair checks and physical record writes.
The root binds configuration and public errors without exposing the
transaction. Publication constructs authenticated remote acquisition and
reads the public update-error bindings when it classifies a failure.
Enrollment and update continue from publication into the same
activation path that Recover uses, with no release and reacquisition of the
locks. Rollback uses the same current-link switch and intent confirmation
steps; recovery of rollback intent can confirm or cancel but cannot switch.
The transaction accepts only transitions authorized by its phase and record.

Copies of the transaction share one lifetime. Overlapping or reentrant calls
fail with `EWOULDBLOCK`. When the callback returns, the transaction rejects
new operations with `os.ErrClosed` and waits for any in-flight operation
before closing directories and releasing locks.

The internal signature verifier knows nothing about installation paths.
The archive parser does not own installation or transaction state.
