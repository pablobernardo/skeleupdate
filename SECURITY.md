# Security policy

## What v0.1.0 checks

| Stage | Boundary |
| --- | --- |
| Discovery | Checks public GitHub metadata and matches an uploaded asset by name for upgrades. |
| Integrity | Does not download bytes or verify checksums. |
| Authenticity | Does not verify signatures, publisher identity or provenance. |
| Installation | Does not unpack, install or activate an update. |
| Recovery | Does not back up or roll back an installation. |

[Request limits](README.md#selection-and-limits) bound discovery, not the
trustworthiness of a release. Treat tags and asset names as untrusted data,
not shell commands or trusted paths. A matching name is not permission to
execute an artifact. Consumers must independently verify any artifact they use.

## Reporting a vulnerability

GitHub private vulnerability reporting is not enabled for this repository.
No dedicated private contact is published. Do not post exploit details,
credentials or sensitive data in a public issue or pull request. If you need
a confidential exchange, request a private contact without disclosing the
vulnerability.
