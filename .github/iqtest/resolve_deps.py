"""Resolve only known frontend patch bumps, keeping a matching manifest and lock."""

import json
import re
import subprocess

FILES = ("frontend/package.json", "frontend/pnpm-lock.yaml")
DIRECT = {"dompurify", "vue-i18n", "@intlify/message-compiler"}
PACKAGES = DIRECT | {"@intlify/core-base", "@intlify/devtools-types", "@intlify/shared"}
PATCH = re.compile(r"(\^?\d+\.\d+\.)(\d+)")
INTEGRITY = re.compile(r"    resolution: \{integrity: sha512-[A-Za-z0-9+/]{86}==\}")


def newer(a, b):
    x, y = PATCH.fullmatch(a), PATCH.fullmatch(b)
    return bool(x and y and x[1] == y[1] and int(x[2]) > int(y[2]))


def lock_bump(lines, i):
    """Separate just the patchable version from the surrounding pnpm text."""
    line = lines[i]
    key = re.fullmatch(r"  '?(.+)@(\d+\.\d+\.\d+)(?:\(vue@.+\))?'?:(?: \{\})?", line)
    if key and key[1] in PACKAGES:
        return key, True
    dep = re.fullmatch(r"      '?([^']+)'?: (\d+\.\d+\.\d+)", line)
    if dep and dep[1] in PACKAGES:
        return dep, False
    value = re.fullmatch(r"        (specifier|version): (\^?\d+\.\d+\.\d+)(?:\(vue@.+\))?", line)
    if value:
        pos = i - (1 if value[1] == "specifier" else 2)
        if pos >= 0 and lines[pos].strip().rstrip(":").strip("'") in DIRECT:
            return value, False
    return None, False


def is_patch_upgrade(old, new):
    # Compare the complete pair, never overwrite an unrelated upstream change.
    before, after = json.loads(old[0]), json.loads(new[0])
    if before == after:
        return False
    for section in ("dependencies", "devDependencies"):
        for name in DIRECT:
            a = before.get(section, {}).get(name)
            b = after.get(section, {}).get(name)
            if a != b:
                if not (isinstance(a, str) and isinstance(b, str) and newer(b, a)):
                    return False
                for content, version in ((old[1], a), (new[1], b)):
                    key = f"'{name}'" if name.startswith("@") else name
                    spec = f"\n      {key}:\n        specifier: {version}\n"
                    if content.partition("\npackages:")[0].count(spec) != 1:
                        return False
                before[section][name] = b
    if before != after:
        return False

    left, right = old[1].splitlines(), new[1].splitlines()
    if len(left) != len(right) or left == right:
        return False
    hash_line = -1
    for i, (a, b) in enumerate(zip(left, right)):
        if a == b:
            continue
        if i == hash_line and INTEGRITY.fullmatch(a) and INTEGRITY.fullmatch(b):
            continue
        x, header = lock_bump(left, i)
        y, _ = lock_bump(right, i)
        if not x or not y or not newer(y[2], x[2]):
            return False
        if a[:x.start(2)] + y[2] + a[x.end(2):] != b:
            return False
        if header:
            hash_line = i + 1
    return True


def pair(ref):
    return [subprocess.check_output(["git", "show", f"{ref}:{path}"], text=True)
            for path in FILES]


def resolve():
    local, official = pair("HEAD"), pair("MERGE_HEAD")
    for old, new, ref in [(official, local, "HEAD"), (local, official, "MERGE_HEAD")]:
        if is_patch_upgrade(old, new):
            subprocess.run(["git", "restore", "--source=" + ref, "--staged",
                            "--worktree", "--", *FILES], check=True)
            print(f"Kept matching frontend patch upgrade from {ref}.")
            return
    print("Frontend differences require manual review.")


if __name__ == "__main__":
    try:
        resolve()
    except (subprocess.CalledProcessError, ValueError, TypeError, AttributeError):
        # The caller reports all still-conflicted files and aborts the merge.
        print("Could not compare both frontend versions safely.")
