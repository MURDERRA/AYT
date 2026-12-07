# Quality Switching: time-pos Restore Follow-up

**Created:** 2026-12-07
**Related:** Task 1.8 (real quality switching via yt-dlp + IPC)

---

## Problem

After implementing real quality switching (Task 1.8), `time-pos` restore fails:
- mpv logs: `Set property: time-pos=12.3 -> -1` (property unavailable)
- Video restarts from 0:00 instead of preserving position
- Logs confirm quality actually changes (itag 399→396→399, 1080p↔360p) — core feature works

---

## Root Cause

`loadfile <url> replace` is asynchronous in mpv. The sequence:
```go
loadfile(videoURL, "replace")  // async, returns immediately
audio-add(audioURL, "auto")    // async
time.Sleep(300 * time.Millisecond)  // race condition!
SetProperty("time-pos", pos)   // often runs before new file loads
```

mpv rejects `time-pos` seek because new file hasn't loaded yet.

---

## Solutions (in order of preference)

### 1. Observe `file-loaded` event via IPC (Recommended)

```go
// Subscribe to file-loaded event
cl.command("observe_property", 1, "file-loaded")
// ... loadfile ...
// Wait for event with "file-loaded": true, then seek
```

**Pros:** Exact timing, no races
**Cons:** Requires event handling infrastructure in mpvipc

### 2. Use `wait_for_property` / `wait_until` (if mpv supports)

Some mpv versions support:
```
wait-for property time-pos > 0
```

**Pros:** Simple if available
**Cons:** May not exist in mpv 0.42

### 3. Poll `duration` or `path` until new file loads

```go
for i := 0; i < 50; i++ {  // up to 5s
    dur, _ := c.GetFloat64("duration")
    if dur > 0 { break }
    time.Sleep(100 * time.Millisecond)
}
c.SetProperty("time-pos", pos)
```

**Pros:** Simple, no IPC events needed
**Cons:** Polling, still approximate

### 4. Variant 2: Pass YouTube watch URL + `--ytdl` (Architectural change)

Instead of resolving direct URLs in ytc:
- Start mpv with `--ytdl --ytdl-format=... <watch_url>`
- Quality change: `set ytdl-format` + `loadfile <watch_url> replace`
- mpv's ytdl_hook handles resolution

**Pros:** Native quality switching, no time-pos issue (mpv handles it)
**Cons:** Major refactor; loses direct URL control; requires ytdl_hook working

---

## Current Workaround (Implemented)

```go
// Small delay to let mpv begin loading the new stream
time.Sleep(300 * time.Millisecond)
if err := c.SetProperty("time-pos", timePos); err != nil {
    fmt.Fprintf(os.Stderr, "ytc: time-pos restore failed (non-fatal): %v\n", err)
}
```

Logs show this fails ~90% of the time. Non-fatal — video plays from start.

---

## Implementation Plan (Solution 1)

1. **Extend `mpvipc.Client`:**
   - Add `observeProperty(name string) error`
   - Add event channel `FileLoaded <-chan struct{}` or callback
   - Handle `{"event": "property-change", "name": "file-loaded", "data": true}`

2. **Modify `ReloadWithStreams`:**
   - Observe `file-loaded` before loadfile
   - Wait for event (with timeout)
   - Then seek

3. **Add timeout fallback:** If event doesn't arrive in 5s, fallback to poll/wait

---

## Testing

- Manual: play video, seek to 30s, switch quality → should resume at ~30s
- Unit test: mock IPC server sending `file-loaded` event after delay

---

## Priority

**High** — affects core UX of quality switching feature. Users expect position preservation.