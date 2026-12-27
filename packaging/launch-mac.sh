#!/bin/sh
# Starts romance and ends at once. If macOS thought romance.app was still
# running, opening it again wouldn't bring its window back.
nohup "$(dirname "$0")/romance" >/dev/null 2>&1 &
