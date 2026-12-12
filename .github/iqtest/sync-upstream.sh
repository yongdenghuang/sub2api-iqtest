#!/usr/bin/env bash
set -euo pipefail

upstream=Wei-Shaw/sub2api
release=$(gh api "repos/$upstream/releases/latest")
tag=$(jq -er 'select(.draft == false and .prerelease == false) | .tag_name' <<<"$release")
current=$(cat .github/iqtest/upstream-version)
stable='^v[0-9]+\.[0-9]+\.[0-9]+$'
if [[ ! $tag =~ $stable || ! $current =~ $stable ]]; then
  echo "Unsupported version: $current -> $tag" >&2
  exit 1
fi
if [[ $(printf '%s\n' "$current" "$tag" | sort -V | head -n 1) != "$current" ]]; then
  echo "Refusing to downgrade from $current to $tag" >&2
  exit 1
fi

# Only integrate a tagged stable release. Never silently accept a moved tag.
git fetch --no-tags "https://github.com/$upstream.git" "refs/tags/$tag:refs/iqtest-upstream/$tag"
upstream_sha=$(git rev-parse "refs/iqtest-upstream/$tag^{commit}")
if [[ $tag == "$current" ]]; then
  if ! git merge-base --is-ancestor "$upstream_sha" HEAD; then
    echo "Recorded version $tag does not match the official commit." >&2
    exit 1
  fi
  echo 'changed=false' >> "$GITHUB_OUTPUT"
  echo "Official $tag is already included. No deployment requested." >> "$GITHUB_STEP_SUMMARY"
  exit 0
fi
if [[ "v$(git show "$upstream_sha:backend/cmd/server/VERSION")" != "$tag" ]]; then
  echo "Official VERSION does not match $tag" >&2
  exit 1
fi

git config user.name 'github-actions[bot]'
git config user.email '41898282+github-actions[bot]@users.noreply.github.com'
branch="automation/upstream-$tag-${GITHUB_RUN_ID}-${GITHUB_RUN_ATTEMPT}"
git checkout -b "$branch"
if ! git merge --no-ff --no-commit "$upstream_sha"; then
  # A merge error without an actual conflict must never be treated as resolved.
  git rev-parse --verify --quiet MERGE_HEAD >/dev/null || exit 1
  if git diff --quiet --diff-filter=U; then exit 1; fi
fi

# The fork owns CI and deployment. Do not import workflows or change the
# updater while it is running. This also works for new/deleted workflows.
git restore --source=HEAD --staged --worktree -- .github/workflows .github/iqtest
if ! git diff --quiet --diff-filter=U -- frontend/package.json frontend/pnpm-lock.yaml; then
  python3 .github/iqtest/resolve_deps.py
fi
if ! git diff --quiet --diff-filter=U; then
  {
    echo "## Official $tag requires conflict resolution"
    echo 'Production branch and VPS were not changed.'
    echo '```'
    git diff --name-only --diff-filter=U
    echo '```'
  } >> "$GITHUB_STEP_SUMMARY"
  git merge --abort
  exit 1
fi
git diff --cached --exit-code HEAD -- .github/workflows .github/iqtest
test "v$(cat backend/cmd/server/VERSION)" = "$tag"
printf '%s\n' "$tag" > .github/iqtest/upstream-version
git add .github/iqtest/upstream-version
git commit -m "Merge official $tag into IQTest edition"
git push origin "HEAD:refs/heads/$branch"
{
  echo 'changed=true'
  echo "sha=$(git rev-parse HEAD)"
  echo "branch=$branch"
} >> "$GITHUB_OUTPUT"
echo "Merged official $tag into $branch. Tests must pass before promotion and deployment." >> "$GITHUB_STEP_SUMMARY"
