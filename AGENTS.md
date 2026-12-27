# Contributing to SkeleUpdate

- Keep the root Go API independent of consumer CLIs. Keep GitHub transport
  and decoding in `internal/github`. Treat remote metadata as untrusted.
- Write code, tests and documentation in English. Prefer the standard
  library and justify dependencies or changes to the minimum Go version.
- Test behavior with local fixtures before changing it. Preserve public
  error identity and run the [development checks](README.md#development).
  Report failures or skipped checks. Keep live requests out of CI.
- Update consumer documentation for public behavior changes. Record scoped
  decisions in [ODD](odd/tasks/README.md), not operational transcripts.
- Version the library independently of consumers. Obtain maintainer approval
  before committing, pushing, merging, tagging or publishing.
