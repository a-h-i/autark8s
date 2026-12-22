# RustFS

What RustFS 1.0.7 does as a single-node S3 service, which the dev platform's S3 service depends on. Gathered 2026-12-15 in rootless Podman 6.2.1 on a pasta network, with a throwaway chain of three, curl, the AWS CLI 1.46.3 and OpenTofu 1.13.11. Every fact was tried (**L**) unless it says otherwise.

- **It runs rootless with a read-only root,** as root of its own user namespace, every capability dropped and no new privileges; it writes to its data folder alone.
- **Memory:** idle, its cgroup holds 31 MB (113 MB resident). A minute after a put and a get of 200 MB, 274 MB with page cache, 167 MB resident. The image is 360 MB (139 MB compressed). It is ready in under a second and stops in 0.3 s.
- **With the console off, 9000 is the only port it listens on.**
- **Settings it needs:** `RUSTFS_CONSOLE_ENABLE=false`; `RUSTFS_CHECK_UPDATE=false`, or it asks the internet for a newer version; and an empty `RUSTFS_OBS_LOG_DIRECTORY`, or it fails to write its logs under a read-only root. The key pair can come from files, and is not in its log.
- **Buckets answer by path and by name** with `--server-domains`, under a wildcard certificate, for any region a request is signed for. Loki, Mimir and Tempo address a bucket as `<bucket>.<endpoint>`.
- **Certificate:** it serves the whole chain of the file it is handed, over TLS 1.3. It reads the file as it starts; a new one is not taken while it runs, nor on SIGHUP. `RUSTFS_TLS_RELOAD_ENABLE=true` with `RUSTFS_TLS_RELOAD_INTERVAL` has it read the file again on a timer.
- **Versioning is as S3 specifies.** While suspended, a write makes or replaces version `null` and the earlier ones stay; a delete leaves a marker of version `null`.
- **Object lock:** a bucket made with it has versioning on and refuses to suspend it (`InvalidBucketState`). A version under compliance mode or a legal hold cannot be removed, with the bypass header either; one under governance mode can with it. Object lock can be turned on later through S3 on a bucket whose versioning is on, as AWS allows.
- **OpenTofu keeps its state** with the backend settings `autark8s` writes; `use_lockfile` works too (a conditional write, `If-None-Match: *`, is refused the second time).
- **Refused:** another secret (`SignatureDoesNotMatch`), an unknown or the default access key (`InvalidAccessKeyId`), no key (`AccessDenied`). Without a key `/health`, `/health/ready` and `/minio/health/live` answer 200, `/rustfs/admin/v3/oidc/providers` an empty list, and the admin, metrics, profile and RPC paths 403.
- **`delete-bucket` refuses one with an object, a version or a marker** (`BucketNotEmpty`); `create-bucket` of one that exists answers success.
- **Names:** `rustfs`, upper case, `_` and fewer than 3 characters are refused, and dots are taken. A bucket `health` can be made, but listing it by path fails, since `/health` is RustFS's own.
- **The AWS CLI from PyPI does not read the system trust store:** it carries its own list of CAs and takes the system's from `AWS_CA_BUNDLE`.
- **Alternatives:** versitygw's versioning is marked experimental and its documentation shows no object lock; MinIO's images can no longer be pulled (2026-12-13).
- **Not tried:** the arm64 image; Loki, Mimir and Tempo as clients.
