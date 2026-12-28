#!/bin/bash
# Runs every unit test in the project:
#   * the platform independent packages (term, keys, config) natively
#   * the Windows-only packages (ui, pty, render) by cross-compiling their
#     test binaries and executing them on Windows (WSL interop)
set -u
cd "$(dirname "$0")/.."
fail=0

echo "== platform independent packages =="
go test -count=1 -cover ./internal/term ./internal/keys ./internal/config || fail=1

echo
echo "== windows-only packages (built here, executed on Windows) =="
OUT=$(mktemp -d)
for p in ui pty render; do
    if ! GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go test -c -cover -o "$OUT/$p.test.exe" "./internal/$p"; then
        echo "  FAIL  build $p tests"; fail=1; continue
    fi
    ( cd "$OUT" && timeout 180 "./$p.test.exe" -test.coverprofile="./$p.cov" )
    rc=$?
    if [ $rc -eq 0 ]; then echo "  ok    internal/$p"; else echo "  FAIL  internal/$p (exit $rc)"; fail=1; fi
done
rm -rf "$OUT"
exit $fail
