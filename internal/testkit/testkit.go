// Package testkit has what the tests of several packages need. Nothing else uses it.
package testkit

import (
	"iter"
	"math/rand/v2"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Seeds gives a number for each round of a test that does random things. Normally those are
// always the same, so that a test fails for everybody or for nobody. With NVSQL_ROUNDS=5m new
// ones come for that long, and NVSQL_SEED=7 repeats the round that failed.
func Seeds(t testing.TB, usual int) iter.Seq[uint64] {
	t.Helper()
	if text := os.Getenv("NVSQL_SEED"); text != "" {
		seed, err := strconv.ParseUint(text, 10, 64)
		if err != nil {
			t.Fatalf("NVSQL_SEED: %v", err)
		}
		return func(yield func(uint64) bool) { yield(seed) }
	}
	if text := os.Getenv("NVSQL_ROUNDS"); text != "" {
		long, err := time.ParseDuration(text)
		if err != nil {
			t.Fatalf("NVSQL_ROUNDS: %v", err)
		}
		return func(yield func(uint64) bool) {
			begin, done := time.Now(), 0
			for time.Since(begin) < long && !t.Failed() && yield(rand.Uint64()) { //nolint:gosec // only picks what to do
				done++
			}
			t.Logf("%d rounds", done)
		}
	}
	return func(yield func(uint64) bool) {
		for seed := range uint64(usual) { //nolint:gosec // never negative
			if !yield(seed) {
				return
			}
		}
	}
}

// Repeating says that there is only the one round that failed. So a test can't expect that
// everything comes up in it.
func Repeating() bool { return os.Getenv("NVSQL_SEED") != "" }

const fullDisk = "NVSQL_FULL_DISK" // set for the program that has one

// OnFullDisk does the work of a whole test in a program of its own, in which a file can't
// grow beyond the limit. So a write ends halfway, as on a disk without space. A new file
// still fits, as it often does there.
func OnFullDisk(t *testing.T, limit uint64, work func(t *testing.T)) {
	t.Helper()
	if os.Getenv(fullDisk) == t.Name() {
		if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &syscall.Rlimit{Cur: limit, Max: limit}); err != nil {
			t.Fatal(err)
		}
		work(t)
		return
	}
	again := exec.CommandContext(t.Context(), os.Args[0], "-test.v", "-test.run=^"+regexp.QuoteMeta(t.Name())+"$") //nolint:gosec // ourselves
	again.Env = append(os.Environ(), fullDisk+"="+t.Name())
	out, err := again.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "--- PASS: "+t.Name()) {
		t.Fatalf("%v\n%s", err, out)
	}
}
