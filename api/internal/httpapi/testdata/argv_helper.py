"""Test stand-in for runner.py: records argv, or sleeps. Used by launch tests."""
import json
import os
import sys
import time

out = os.environ.get("ARGV_HELPER_OUT")
if out:
    with open(out, "a") as f:
        f.write(json.dumps(sys.argv[1:]) + "\n")
if os.environ.get("ARGV_HELPER_SLEEP"):
    time.sleep(60)
