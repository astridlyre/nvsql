# Security

If you find a vulnerability in nvsql, please don't open an issue. Report it
[in private](https://github.com/astridlyre/nvsql/security/advisories/new) instead, with what
one has to do to see it. Leave out passwords and the names of your servers.

Only the latest release gets fixes.

## Checking a download

GitHub signs a statement about each archive, from 0.5.0 on: which commit it was built from,
and that nobody touched it since. The [GitHub CLI](https://cli.github.com) checks it:

```sh
gh attestation verify nvsql-v0.5.0-linux-amd64.tar.gz --repo astridlyre/nvsql
```

On Linux with Go, you can also build the archives yourself. They have the same checksums as
those in the `SHA256SUMS` of the release:

```sh
git clone --branch v0.5.0 https://github.com/astridlyre/nvsql.git
cd nvsql
./scripts/dist.sh
cat dist/SHA256SUMS
```
