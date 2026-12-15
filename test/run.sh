#!/bin/sh
# Run the off-device shell tests. Bloom's verbs only exist on the handheld and
# grout-cli ships for arm64, so test/stubs/ stands in for both and the tests
# drive the real app.sh against them.
set -e
TEST_DIR="$(cd "$(dirname "$0")" && pwd)"
REPO_DIR="$(dirname "$TEST_DIR")"
chmod +x "$TEST_DIR"/stubs/*

# BusyBox ash is what Bloom runs; dash is the strictest common POSIX shell.
ran=""
for SH in "busybox sh" dash; do
    command -v "${SH%% *}" >/dev/null 2>&1 || continue
    echo "### app.sh under $SH"
    # shellcheck disable=SC2086 # "busybox sh" is a command and its argument
    TEST_SH="$SH" $SH "$TEST_DIR/app.test.sh" "$REPO_DIR/Grout.app" "$TEST_DIR/stubs"
    ran=1
done
if [ -z "$ran" ]; then
    TEST_SH="sh" sh "$TEST_DIR/app.test.sh" "$REPO_DIR/Grout.app" "$TEST_DIR/stubs"
fi
echo "all shell tests passed"
