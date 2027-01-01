# CUT reviewed automatic free qualification

The existing dedicated public branch `ci/high-profile-qualification-20270101` alone has two explicit push-only callers. Each is path-filtered to **one exact request file**, with no wildcard, default/main branch, schedule, PR, tag, workflow-run, external dispatch, release or self-hosted/paid runner. Both use the existing reusable manual recipe from the **same commit** and fixed inputs: Android `color-pilot-files` on standard Ubuntu 24.04, Windows `windows` on standard Windows 2025. No Apple, long-software, installed-host or installer-build target is reachable through these automatic callers. Android and Windows retain every previous actual-media, permission, cleanup and aggregate requirement. A successful build is not an actual qualification.

An owner-reviewed future *single* fast-forward source update on this branch may create/update one or both of:

- `Geminert6-CUT/qa/ci/requests/android-color-pilot-files.request`
- `Geminert6-CUT/qa/ci/requests/windows.request`

The corresponding file must be an ordinary Git 100644 blob with exactly three ASCII lines (including terminal newline):

```text
CUT reviewed automatic CI v1
lane=color-pilot-files
request=<new 32 lowercase hexadecimal characters>
```

Use `lane=windows` for the Windows marker. Select a fresh request value and include the marker and regenerated **entire** `PUBLIC-SOURCE-SHA256SUMS.txt` in the same independently reviewed source commit. A marker-only commit, delete, unchanged marker, wrong lane/format, dirty/mismatched checkout, multi-commit/merge/force/new-branch push, different repository/ref/caller/actor, or private repository is refused before tool provisioning. The runtime checks platform push-event identity, exact head and single parent before/after, actual marker change and full source inventory; the GitHub paths filter is only the first boundary. A clear request is not an independently reviewed source proof: reviewers/owner must still approve exact code and manifests before including the marker. The provisioning commit installs only configuration, guard/tests/docs; **it creates no request marker**, so it launches no automatic media runs.

Existing manual dispatch choices and direct owner scope are unchanged. The reusable job refuses other callers; the automatic job shares its manual lane's existing concurrency group: at most one running and one pending job. A newer matching owner/branch wrapper request may replace a pending job even if its marker is subsequently rejected by runtime preflight; an automatic request does not cancel the running job. Avoid another marker push until the pending request should be superseded. A direct owner manual dispatch retains previous cancellation behavior. Avoid manually dispatching the same commit too. Invalid or non-owner reusable callers have separate rejection groups, never an authorized lane group. GitHub's own path-filter delivery limits can skip a run or send a rejected request; no guarantee of automatic success, no bypass or paid fallback. Actual runner and output evidence still determine qualification. Automatic runs neither install on a user device nor claim physical, UHD or ordinary release support.

References: [GitHub reusable workflows](https://docs.github.com/en/actions/how-tos/reuse-automations/reuse-workflows), [workflow syntax and branch/path filters](https://docs.github.com/en/actions/reference/workflows-and-actions/workflow-syntax), [caller event context](https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows). No billing setting, permissions beyond read-only contents, key, secret, external API request or branch protection is changed by this code.

## First automatic routing verification

The reviewed setup revision is installed on the dedicated qualification branch. This documentation-only follow-up includes exactly one Android request marker to verify automatic routing using the previously qualified software Color Pilot. It does not change product code, labels, media fixtures, permissions, or manual workflows. The live CI result must be checked separately; this note does not certify that the trigger or any new release has passed.
