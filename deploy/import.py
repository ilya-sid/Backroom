#!/usr/bin/python3
"""Initialize empty integration configuration without importing local secrets."""
import json, os, sys
from pathlib import Path
path = Path(sys.argv[1])
for name in ("services.json", "links.json"):
    dest = path / name
    if not dest.exists():
        fd = os.open(dest, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600)
        with os.fdopen(fd, "w") as f:
            json.dump({}, f)
