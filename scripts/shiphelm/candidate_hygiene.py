"""Full-tree public candidate checks; exceptions are exact audited lines."""

import hashlib
from pathlib import Path
import re
import sys

# PLAN_SPEC v4: exact path and SHA-256 of each approved security check,
# PEM marker or historical governance line. Changes require renewed review.
AUDITED_LINES = {
    ('apps/backend/internal/config/packaging_security_test.go', '3430b97ab8fb7e468ebb2baf9af7b5ee225c301c3439e97416147cb2bfabf535'),
    ('apps/backend/internal/logic/abee_daily_summary_prompt.go', 'f23996927f8b9c735d1caf2278788d5163d4694b37b4a023b694218bfafcde92'),
    ('apps/backend/internal/logic/nexus_knowledge_api_logic.go', '576c0ef8d90e53a3d88091a3cf555dc734d51b59b3186785bd0d7166c5c8a42c'),
    ('apps/frontend/AGENTS.md', '9f752e3ac7d9fa726333756f0368e4b50bf59a28ca977be78f9c8aea0ba87187'),
    ('apps/frontend/AGENTS.md', 'beece03991489f7e97f6d6ddc7193fb976204f308af5bcbddf724fdea53ca002'),
    ('docs/architecture/overview.md', '280f52657514b2ca3d4a37a5838dce47f5c272e006d3a673a3fcbaea3cf09fd8'),
    ('docs/automation/multica-instructions/verifier-agent.md', 'e759771b5b58e882b899945b909bd8449add69a1ec5c99d81d0831fbee4a5664'),
    ('docs/automation/multica-workflow.md', '8462fb7da8d5bfd27589a00da4a34b588ebf44df7ba0811448cbf67caee459d6'),
    ('docs/instabox-dev-setup.md', 'c042134e9bbe4a0ac2291089f97374b58f6063b498f9dc38a3d0c2a523c66cc4'),
    ('docs/roadmap.md', 'b3faab9fca1c5158cee15f20a12c10154a8c50451fdfeffbbe60814d9cd62eb6'),
    ('docs/roadmap.md', '1f7fc69ac0600fa74d1e5906ff211bab305b68ec3e81d0b666248d6c690a91b4'),
    ('docs/roadmap.md', '806577ddbff7d72e2fa613c74519978a67772edcf17501371686f98cdbd87cec'),
    ('docs/roadmap.md', '32fc945ee4c09d8862acbaba88e0afd66d5712a54dc30f2688d9d74043762af9'),
    ('docs/roadmap.md', '9f1ebb2234cb11e930141f358491474c89d872d454fc8935af31eb65a1036870'),
    ('docs/roadmap.md', '80c74923eb5c983a96b208e6b0e8c73e93f5524306412152608d7a5e25376ce7'),
    ('docs/roadmap.md', '49c24bd9cf7941752cc4c75c7b568426c2379950e9a6def09f525e254449044b'),
    ('docs/roadmap.md', 'a4b1d20224f550e9b9aa3dcbfd093604b66e4c3c66f19de5dc1dd23be32d03dc'),
    ('docs/roadmap.md', 'd83dc3d58cf6f0a8f67f07a3537a2069f457028f30a0a25d1c255eeca9a05731'),
    ('docs/roadmap.md', '981fbb2b82ec8462ccdaf2d72b200ae0c8ebe675dca39ef307d8f6bc0e007ad2'),
    ('docs/roadmap.md', 'b87dc7f17fc13f0916fe8cc0048c61c0c9a21dc7333eafc896db6f8eb074a936'),
}

INTERNAL = re.compile(r"fulltrust\.link|gatexsecurity\.com|halftrust\.xyz|nexus-dev-image|@gate/", re.I)
PEM_BLOCK = re.compile(r"-----BEGIN (?:[A-Z ]+ )?PRIVATE KEY-----\s+[A-Za-z0-9+/=\s]{32,}-----END (?:[A-Z ]+ )?PRIVATE KEY-----")
EXECUTABLE = (b"\x7fELF", b"MZ", b"\xcf\xfa\xed\xfe", b"\xfe\xed\xfa\xcf")


def scan_candidate(root, secret_patterns, forbidden_paths):
    root = root.resolve()
    if not root.is_dir():
        print("ERROR: candidate root must be a directory", file=sys.stderr)
        return 2
    errors = []
    count = 0
    for path in sorted(root.rglob("*")):
        rel = path.relative_to(root).as_posix()
        if path.is_symlink():
            errors.append(f"{rel}: symbolic links are not allowed")
            continue
        if path.is_dir():
            continue
        if not path.is_file():
            errors.append(f"{rel}: not a regular file")
            continue
        count += 1
        data = path.read_bytes()
        if any(pattern.search(rel) for _, pattern in forbidden_paths) or data.startswith(EXECUTABLE):
            errors.append(f"{rel}: forbidden binary or artifact")
        text = data.decode("utf-8", errors="ignore")
        if PEM_BLOCK.search(text):
            errors.append(f"{rel}: private key block")
        for number, line in enumerate(text.splitlines(), 1):
            approved = (rel, hashlib.sha256(line.encode()).hexdigest()) in AUDITED_LINES
            if INTERNAL.search(line) and not approved:
                errors.append(f"{rel}:{number}: internal identifier")
            for name, pattern in secret_patterns:
                if pattern.search(line) and not (name == "private_key" and approved):
                    errors.append(f"{rel}:{number}: {name}")
    if errors:
        print(f"HYGIENE CHECK FAILED ({len(errors)} issue(s)):")
        for error in errors:
            print("  - " + error)
        return 1
    print(f"Candidate hygiene passed ({count} file(s)).")
    return 0
