"""Test stand-in for runner.py: records argv, or sleeps. Used by launch tests."""
import json
import os
import sys
import time

out = os.environ.get("ARGV_HELPER_OUT")
if out:
    with open(out, "a") as f:
        f.write(json.dumps(sys.argv[1:]) + "\n")
env_out = os.environ.get("ARGV_HELPER_ENV_OUT")
if env_out:
    with open(env_out, "a") as f:
        f.write("has_token=%s\n" % ("CONSOLE_LAUNCH_TOKEN" in os.environ))
        f.write("has_openrouter_key=%s\n" % ("OPENROUTER_API_KEY" in os.environ))
if os.environ.get("ARGV_HELPER_SLEEP"):
    time.sleep(60)
