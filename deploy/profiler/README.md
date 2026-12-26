# Optional local CPU profiler

This opt-in helper is for native Linux installations using systemd and cgroup v2. Leave `TOUCHGRASS_PROFILER=off` on unsupported hosts. Trends work independently. Never grant performance monitoring capabilities to the web server.

## Before enabling in staging

1. Verify the installed kernel and distribution's `/usr/bin/perf` support user-mode software CPU-clock events, cgroup filtering and frame-pointer call chains. The helper also needs `/bin/sleep`. A blocked event, unsupported controller or missing executable must leave capture unavailable. Keep kernel security settings intact.
2. Identify a dedicated unprivileged Touch Grass service account. The socket sample assumes `touchgrass`. If it differs, set `SocketUser` in the socket unit to that exact account before starting it. Never share this account with an application. Any process using that UID can invoke the local helper independently of the web UI's access checks.
3. Build from the same revision as the server for the staging host architecture. From the source root on Linux, install the reviewed binary and units.

```sh
CGO_ENABLED=0 go build -trimpath -o ./touchgrass-profiler ./cmd/touchgrass-profiler
sudo install -D -o root -g root -m 0755 ./touchgrass-profiler /usr/local/libexec/touchgrass-profiler
sudo install -o root -g root -m 0644 deploy/profiler/touchgrass-profiler.socket deploy/profiler/touchgrass-profiler@.service /etc/systemd/system/
sudo systemd-analyze verify /etc/systemd/system/touchgrass-profiler.socket /etc/systemd/system/touchgrass-profiler@.service
sudo systemctl daemon-reload
sudo systemctl enable --now touchgrass-profiler.socket
```

4. Configure the server with `TOUCHGRASS_DIAGNOSTICS=observe` and `TOUCHGRASS_PROFILER=on`. Keep the local Docker inventory enabled. Set `TOUCHGRASS_PROTECTED_ROUTE` to a canonical route family when protecting a business-critical endpoint, with its configured Nginx timing log. Restart only the Touch Grass server to load settings.
5. Compare against the [staging gates](../../docs/superpowers/plans/2026-12-27-container-profiling.md). In a dedicated staging environment, use simultaneous, distinct CPU hot loops in two isolated targets. Verify only the selected fixture appears, in both the graph and ranked table. Check a native binary built with symbols and frame pointers, then the real runtime. Test cancellation, target replacement and blocked reads. Inspect CPU, RSS and latency before enabling any other target.

## Interpretation and limits

The probe checks whether the target resolves, the executable exists and the helper can open a disabled user-mode cgroup CPU-clock event on CPU 0. The probe cannot guarantee stack unwinding, target activity, event support on every CPU, or usable symbols. A successful capture samples a cgroup at a requested 49 Hz for 15 seconds. Individual frame labels remain sensitive code metadata. Restrict access accordingly.

For [Node.js](https://nodejs.org/en/learn/diagnostics/flame-graphs), compare default behavior with an opted-in disposable fixture running with `--interpreted-frames-native-stack --perf-basic-prof-only-functions`. The runtime can write symbol maps in its own PID and mount namespaces. A host-side helper with a private temporary directory may still see unresolved JavaScript frames. The helper does not expose host temporary files, import untrusted map files, alter application flags, or guarantee JavaScript symbols. Keep partial results labeled as such. Stripped binaries and missing frame pointers can also prevent useful profiles.

The helper verifies the peer UID and a fixed set of targets, locks the helper inode for one capture and rechecks target generation. It streams through pipes, aggregates in memory and bounds the result to 240 stacks with 64 frames per stack. Unrecognized, oversized or excess frames become `[unknown]`. A disconnected caller, command failure or timeout discards the result. The systemd instance has an independent 22-second runtime limit and a 64 MiB memory ceiling. No raw samples are stored. Review [Linux perf access controls](https://docs.kernel.org/admin-guide/perf-security.html) before installation. Do not add broader capabilities to improve symbol access.

## Disable

Cancel the active profile, set `TOUCHGRASS_PROFILER=off` and restart Touch Grass. Run `sudo systemctl disable --now touchgrass-profiler.socket`. An existing helper instance terminates within the configured service timeout. Check that no helper sessions remain with `systemctl list-units 'touchgrass-profiler@*.service'`. No monitored workload restart is required.

## Reproducing the isolated ARM64 check

The integration tests include an opt-in recorder and a separate CPU workload. Run on a disposable local Docker engine with cgroup v2. The recorder accepts no user-selected target. It resolves its own cgroup and requires at least 80% of samples to contain its fixture symbol. It fails if it sees the other workload's symbol. In a shell at the repository root on an ARM64 machine, use a local Alpine image with the perf package installed.

```sh
scratch=$(mktemp -d)
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go test -c -tags integration -o "$scratch/check" ./internal/profiler
docker build -t local-profiler-fixture - <<'DOCKER'
FROM alpine:3
RUN apk add --no-cache perf
DOCKER
fixture() {
  docker run --rm --read-only --network none --cgroupns=host --cap-drop ALL \
    --cpus=.5 --memory=96m --tmpfs /tmp:rw,nosuid,noexec,size=16m \
    --mount type=bind,src="$scratch/check",dst=/test,readonly "$@"
}
fixture -e TG_TEST_PEER=1 local-profiler-fixture /test -test.run '^TestPeerWorkload$' -test.v &
peer=$!
fixture --cap-add PERFMON -e TG_TEST_OWN_PROFILE=1 local-profiler-fixture /test -test.run '^TestOwnCgroupProfile$' -test.v
wait "$peer"
```

This exercises the real cgroup resolver, perf pipeline and stack aggregation. It does not exercise the actual systemd installation or measure the monitored application's latency. A local ARM64 run with perf 7.1.5 identified the hot function in 316 of 357 samples with the peer workload present. A separate Node 24.24.0 experiment with perf in the **same** PID and temporary-file namespaces resolved the named loop in 0 of 145 samples by default and 144 of 144 with the two V8 flags. This result does not establish symbol visibility across containers. Keep the helper isolated even when names are missing.
