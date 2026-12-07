# Tech Debt Tracker

*Collected during Phase 1-2 implementation (2026-12-07)*

---

## 1. Quality Switching: time-pos Restore Fails

**File:** `internal/mpvipc/ipc.go` — `ReloadWithStreams`

**Problem:** `time-pos` restore fails because mpv tries to seek before the new file loads. Logs show `Set property: time-pos=12.3 -> -1`.

**Root cause:** `loadfile` is async; 300ms sleep is a race condition.

**Solutions:**
1. Observe `file-loaded` event via IPC before seeking (recommended)
2. Use mpv `wait_until` / `wait-for` if available
3. Variant 2: pass YouTube watch URL + `--ytdl` instead of direct URLs

**Priority:** High — affects UX (video restarts from 0:00 on quality change)
**Effort:** Medium — requires IPC event handling

---

## 2. Audio Track Duplication on Quality Switch

**File:** `internal/mpvipc/ipc.go` — `ReloadWithStreams`

**Problem:** `audio-add` fails with "ao2 already has audio" — existing audio from `--audio-file` persists. Non-fatal but leaves old audio track.

**Solution:** Explicitly remove old audio track before adding new, or use `--audio-file` replacement pattern.

**Priority:** Medium — may cause confusion if audio language/track changes
**Effort:** Low-Medium

---

## 3. Single Video vs Playlist Code Paths Still Diverge

**Files:** `internal/player/player.go` vs `overlay.go`, `main.go`

**Problem:** Despite Task 2.2 consolidation of args, single-video path still resolves stream URLs via yt-dlp upfront while playlist uses mpv's ytdl_hook. This causes inconsistency in:
- Cookie handling (browser passed explicitly vs via ytdl-raw-options)
- Format selection (explicit format string vs ytdl-format)
- Quality switching (manual reload vs ytdl_hook)

**Solution:** Consider unifying to always use mpv's ytdl_hook for both (Variant 2 from quality switching).

**Priority:** Medium — architectural inconsistency
**Effort:** High — requires rearchitecting playback

---

## 4. No Unit Tests for main.go (TUI Logic)

**Problem:** Core TUI logic (navigation, search, sidebar, quality picker, playback) has no unit tests. Only `sidebar_test.go` tests sidebar content navigation.

**Solution:** Add tests for:
- `updateQuality` / `updateQuality` key handling
- `updateSidebarContent` (partially covered)
- `cmdLoadStream` / `cmdLoadSidebarTab`
- Search flow

**Priority:** Medium — regression risk
**Effort:** Medium — requires bubbletest or similar

---

## 5. Hardcoded yt-dlp Format Strings

**Files:** `internal/search/search.go`, `internal/config/config.go`

**Problem:** Format strings duplicated and hardcoded:
- `bestvideo[ext=mp4]+bestaudio[ext=m4a]/best[ext=mp4]/best` (search.go:111)
- Quality presets in config.go repeat similar patterns

**Solution:** Centralize format string construction; generate from quality constraints.

**Priority:** Low — maintenance burden
**Effort:** Low

---

## 6. Error Handling Inconsistency

**Files:** Various

**Problem:** Some functions return `SearchError`, others plain `error`. `FetchComments` returns `SearchError` (via retry), but `SendLike` returns plain errors.

**Solution:** Standardize on `SearchError` or custom error types across all packages.

**Priority:** Low
**Effort:** Medium

---

## 7. Log Rotation / Size Limits

**Files:** `main.go`, `internal/search/search.go`, `internal/player/player.go`, `overlay.go`

**Problem:** Logs written to `logs/*.log` with no rotation or size limit. Long sessions will grow indefinitely.

**Solution:** Add log rotation (max size, max files) using `lumberjack` or similar.

**Priority:** Low
**Effort:** Low

---

## 8. Browser Cookie Extraction Fails Silently on Some Setups

**File:** `internal/ytapi/ytapi.go` — `extractCookies`

**Problem:** `yt-dlp --cookies-from-browser` fails on:
- Firefox with multiple profiles
- Chrome with encrypted cookies (keyring)
- Browsers not closed (file lock)

**Solution:** Better error messages guiding user to close browser / select profile.

**Priority:** Medium — common user issue
**Effort:** Low-Medium

---

## 9. No Integration Tests

**Problem:** No end-to-end tests covering:
- Search → Play → Quality switch → Comments
- Sidebar → Playlist → Play all
- Auth flow (history, watch later, liked)

**Solution:** Consider `bubbletest` for TUI integration tests or external script with expect/pty.

**Priority:** Medium
**Effort:** High

---

## 10. Config Validation Incomplete

**File:** `internal/config/config.go`

**Problem:** `QualityIdx` bounds checked but `AudioOnly` + `QualityIdx` sync not enforced at load time. `MPVArgs` not validated.

**Solution:** Add `Validate()` method called on load; return descriptive errors.

**Priority:** Low
**Effort:** Low

---

## Summary

| Priority | Count |
|----------|-------|
| High     | 1     |
| Medium   | 6     |
| Low      | 3     |

**Total: 10 items**

---

## Next Steps

1. Create GitHub Issues for High/Medium items
2. Address #1 (time-pos) as part of quality switching follow-up
3. Address #7 (log rotation) before production release
4. Invest in #4 (unit tests) for regression prevention