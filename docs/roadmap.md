# Roadmap

## Published in v0.1.0

- **UPDATE-001** delivered public GitHub release discovery.
- **UPDATE-001A** separated GitHub transport from the public Go API.

## SkeleFoo adoption

SkeleFoo v0.3.0 shipped with SkeleUpdate v0.1.0.
FOO-UPD-001 integrated the published module without `replace` or
local dependencies. It used Go 1.27.5, retained JSON v1 and kept the default
path offline. This was discovery adoption, not adoption of `Download`.

Fourteen temporary equivalent builds used Go 1.27.5 on Darwin ARM64 with
CGO off. The following raw sizes are reference points, not platform budgets:

| FOO-UPD-001 build | Raw bytes |
| --- | ---: |
| Previous consumer | 7,127,698 |
| Minimum HTTPS consumer | 12,966,386 |
| Library linked, no CLI integration | 13,018,194 |
| Integrated consumer | 13,018,450 |

The first HTTP/TLS use accounted for about 99.1% of the raw size increase in
this experiment. Integration was 52,064 bytes above minimum HTTPS. The
compressed package went from 7,188,107 to 3,581,244 bytes with `-s -w`.
These figures are specific to those builds and do not predict size on other
targets, with another toolchain, or with an already-linked HTTP stack.

For UPDATE-002, compare temporary `Check`-only and `Check` plus `Download`
consumers under identical settings. Compare raw and compressed sizes, each
with default and `-s -w` builds. FOO-UPD-001 is a baseline reference, not a
measurement of the incremental download cost.

## Not shipped

UPDATE-002's verified download is in development; install and activation
remain out of scope. UPDATE-003 is planned, without a release target.

Windows support for `Download` is deferred to a separate increment. Validate
private file access with SkeleLab before enabling it. `Check` is unaffected.

## Proposed directions

SkelePress and SkeleHub are potential consumers. Broader platform adoption
would require validating each consumer's toolchain and asset naming rules.
The macOS ARM64 example is not a platform support matrix.
