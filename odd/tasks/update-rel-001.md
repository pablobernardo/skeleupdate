# UPDATE-REL-001 — Prepare SkeleUpdate v0.2.0
Baseline 80f3bbb. Documentation only; no change to the library or build.

## Specs
S1. Describe Check, Download and DownloadAuthenticated, their distinct guarantees and limitations. Preserve historical measurements and adoption evidence.
S2. Integrate the documentation and check CI and tree equivalence before tagging. Preserve v0.1.0.
S3. Publish an annotated v0.2.0 tag and stable GitHub release without binaries. Verify tag CI and independent Go module consumption.

## Tasks
T1 S1 — Documentation, examples and link checks in this preparation commit.
T2 S2 — Merge the reviewed preparation and verify the resulting tree.
T3 S3 — Verify publication and consumer behavior outside the checkout.

## Log
L1. UPDATE-002A/B/C integrated through PRs #4–#7. The release scope is not a publication claim. See [GitHub Releases](https://github.com/pablobernardo/skeleupdate/releases) for publication status.
