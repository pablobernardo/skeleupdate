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

## v0.2.0 scope

UPDATE-002 adds mandatory SHA-256 checks to both download paths. Consumers
choose `Download` for integrity or `DownloadAuthenticated` to also require
Minisign authentication. See [releases](https://github.com/pablobernardo/skeleupdate/releases) for availability.

### UPDATE-002 size comparison

Equivalent temporary Go 1.27.5 darwin/arm64 consumers at `417c8ca`, CGO off,
`-trimpath`, stripped with `-s -w`, gzip with `-n -9`. All values in bytes.

| Operations linked | Normal | Normal gzip | Stripped | Stripped gzip |
| --- | ---: | ---: | ---: | ---: |
| Check | 9,413,522 | 5,316,926 | 6,335,954 | 2,632,348 |
| + Download | 9,537,538 | 5,384,839 | 6,419,938 | 2,667,390 |
| + DownloadAuthenticated | 9,589,570 | 5,418,670 | 6,453,314 | 2,683,380 |

The last step added 15,990 compressed stripped bytes in this consumer.
These are not measurements of a published application.

## Not shipped

UPDATE-003 adds managed installation, activation and offline recovery on
macOS ARM64 with cgo. UPDATE-003D adds public version inspection and explicit
offline rollback to the retained previous version on that same build. Rollback
requires separate approval and is not part of crash recovery. These APIs are
not in v0.2.0; there is no release target here.

Windows support for both download operations is deferred to a separate increment. Validate
private file access with SkeleLab before enabling it. `Check` is unaffected.

## Proposed directions

SkelePress and SkeleHub are potential consumers. Broader platform adoption
would require validating each consumer's toolchain and asset naming rules.
The macOS ARM64 example is not a platform support matrix.
