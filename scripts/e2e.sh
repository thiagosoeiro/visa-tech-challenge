#!/bin/sh
# Runs the end-to-end tests against a throwaway copy of the compose stack and
# always tears it down, volume included, exiting with the test exit code.
# The stack runs under its own project name, so it never touches the data
# volume of the stack `./run` starts; both publish port 8080, so stop that
# one first.
set -u

cd "$(dirname "$0")/.." || exit 1

project=ledger-e2e
compose() { docker compose --project-name "$project" "$@"; }

teardown() {
  status=$?
  compose down --volumes --remove-orphans
  exit "$status"
}
trap teardown EXIT
trap 'exit 130' INT TERM

compose up --build --detach || exit 1
go test -tags e2e -count=1 ./e2e/...
