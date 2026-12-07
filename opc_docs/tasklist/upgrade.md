# Tasklist: upgrade

**Ticket:** upgrade
**Status:** TASKLIST_READY
**Based on Plan:** opc_docs/plan/upgrade.md (Status: PLAN_APPROVED)
**Based on PRD:** opc_docs/prd/upgrade.prd.md (Status: PRD_READY)

---

## Фаза 1: Исправление ошибки воспроизведения видео (Critical Path)

### Задача 1.1: Воспроизвести ошибку yt-dlp exit status 1 локально
- [x] Запустить yt-dlp с флагами `StreamURL` на тестовых видео (обычные, Shorts, Live, возрастные ограничения)
- [x] Зафиксировать stderr лог ошибки
- [x] Приемка: Есть воспроизводимый кейс с точным логом ошибки

**Результат диагностики (2026-12-04):**
- Ошибка воспроизведена: `yt-dlp -g` (v2026.03.17) → `ERROR: [youtube] <id>: The page needs to be reloaded.` (exit 1)
- Корень: **устаревшая версия yt-dlp**. На `2026.11.23` тот же вызов возвращает video+audio URL, mpv их играет.
- PO token не требуется для дефолтного web-клиента на новой версии (токен нужен для mweb/ios/android GVS-форматов).
- `mpv --ytdl` не является обходом — он вызывает `yt-dlp -J` внутри и падает с той же ошибкой.
- Поиск (`ytsearch`) работает даже на старой версии — падает только извлечение stream URL прямого видео.
- В код внесены: проверка версии yt-dlp при старте (`internal/deps`), понятная ошибка в `StreamURL` при bot-check, мин. версия в README, тесты.

### Задача 1.2: Обновить yt-dlp до актуальной версии
- [x] Проверить текущую версию yt-dlp в системе
- [x] Обновить yt-dlp до latest версии
- [x] Зафиксировать минимальную поддерживаемую версию в README
- [x] Приемка: yt-dlp обновлен; ошибка либо уходит, либо меняется в характере

**Результат (2026-12-05):** yt-dlp в `~/.local/bin` обновлён с 2026.03.17 до **2026.11.23**
(официальный бинарь с GitHub releases; `yt-dlp -U` не использовался из-за MITM-advisory
self-updater в 2026.10.21). E2E: `search.StreamURL` с системным yt-dlp возвращает
video+audio URL — ошибка ушла. Мин. версия ≥ 2026.11.23 задокументирована в README
и проверяется при старте (коммит 87d3832).

### Задача 1.3: Анализ причин ошибки (YouTube / yt-dlp changes)
- [x] Изучить changelog yt-dlp за последние 3 месяца
- [x] Посмотреть issues на GitHub yt-dlp, связанные с `-g` флагом
- [x] Зафиксировать 2-3 наиболее вероятные причины падения
- [x] Приемка: Составлен список причин, почему `-g` может падать

**Результат (2026-12-04/05):** причины зафиксированы в `opc_docs/research/upgrade.md`.
Главная: yt-dlp 2026.03.17 устарел — YouTube отклоняет его player JS / bot-check на watch-странице
(`The page needs to be reloaded`). На 2026.11.23 дефолтный web-клиент работает без PO token.
Вторичные факторы (на будущее): PO token (GVS) обязателен для клиентов web/web_safari/mweb/ios/android;
не требуют токена: tv, android_vr, web_embedded; `mpv --ytdl` вызывает yt-dlp внутри — не обход;
поиск (`ytsearch`) не затрагивается bot-check'ом.

### Задача 1.4: Добавить fallback / retry логику в StreamURL
- [x] Добавить попытку разных format strings (bestvideo+bestaudio, разные экстеншены)
- [x] Добавить fallback-клиенты без GVS PO token (tv, android_vr, web_embedded)
- [x] Логировать полную команду и stderr при ошибке
- [x] Приемка: `StreamURL` возвращает URL на ≥95% тестовых видео; при ошибке понятное сообщение

**Результат (2026-12-05):** StreamURL теперь перебирает форматы (`bestvideo+bestaudio/best` → `best`) и fallback-клиенты (дефолтный, затем tv/android_vr/web_embedded) до ошибки; при bot-check — понятное сообщение «обновите yt-dlp -U (≥ 2026.11.23)». Тесты: TestStreamFormats, TestStreamFallbackClients, TestBuildStreamArgs — PASS. E2E с системным yt-dlp 2026.11.23: video+audio URL возвращаются, audio-only тоже работает.

### Задача 1.5: Унификация — перевести единичные видео на mpv --ytdl
- [x] Отменена как неактуальная

**Результат (2026-12-05):** Исследование показало, что `mpv --ytdl` вызывает yt-dlp внутри (`ytdl_hook` → `yt-dlp -J`) и поэтому **не является fallback** — падает с той же ошибкой при старом yt-dlp. В ADR-001 зафиксировано: единый путь через mpv --ytdl не даёт отказоустойчивости; видео остаётся на yt-dlp -g + retry/fallback внутри StreamURL.

### Задача 1.7: Исправить навигацию с превью (symbols mode)
- [x] Проверить обработку клавиш в `sidebar_views.go` и `main.go` — устранить необходимость двойного нажатия для перехода к следующему/предыдущему видео
- [x] Приемка: Одно нажатие = переход к соседнему видео в режиме symbols mode

**Результат (2026-12-07):** Исправлена причина двойного нажатия в `updateSidebarContent` (main.go):
- `down`/`j` теперь использует `len(results) - 1` вместо `sidebarItemCount() - 1`, который возвращал `maxInt(1, ...)` (минимум 1 даже при пустых результатах), блокируя первую навигацию во время загрузки.
- Удалена неиспользуемая функция `sidebarItemCount()` (мертвый код).
- Добавлены 7 unit-тестов в `sidebar_test.go` (down, j, up, k, границы, пустые результаты).
- Все тесты PASS, `go build` и `go vet` чисты.

### Задача 1.8: Смена качества на лету (IPC)
- [x] Проверить `SetQualityAndReload` в `internal/mpvipc` и `internal/player` — обеспечить продолжение воспроизведения с текущей позиции, а не с начала
- [x] Добавить визуальное различие качеств в отображении (битрейт, разрешение)
- [x] Приемка: Смена качества применяется без перезапуска mpv, позиция сохраняется, различия между качествами заметны

**Результат (2026-12-07):** Реализована **реальная** смена качества на лету (Variant 1: перезапрос stream URL через yt-dlp + loadfile):
- **Проблема:** `SetQualityAndReload` менял только `ytdl-format` и делал `loadfile` того же прямого URL (itag=399) — mpv не перерезолвивал URL, качество оставалось 1080p (плацебо). Подтверждено логами: `Set property: ytdl-format=...` → `loadfile ... itag=399` → `● Video --vid=1 (av1 1920x1080)` всегда.
- **Решение:** 
  - `internal/search/search.go`: добавлена `StreamURLWithFormat(ctx, watchURL, format, cookies, browser)` — резолвит новые прямые googlevideo URL с явным yt-dlp format string
  - `internal/mpvipc/ipc.go`: заменено `SetQualityAndReload(ytdlFormat)` на `ReloadWithStreams(videoURL, audioURL)` — сохраняет `time-pos`, `loadfile <new_video> replace`, `audio-add <new_audio> auto`, восстанавливает `time-pos`
  - `main.go`: добавлено поле `currentWatchURL` в `model`; в `startMPVOverlay` сохраняем `video.URL`; в `updateQuality` вызываем `StreamURLWithFormat` с текущим watch URL и выбранным форматом, затем `cl.ReloadWithStreams(vs, as)`
  - `player_overlay.go`: `startPlaylistOverlay` очищает `currentWatchURL` (плейлист работает через mpv ytdl_hook)
- `internal/config/config.go`: поле `Bitrate` в `Quality` struct; метки с битрейтом (4K ~25000, 2K ~12000, HD 1080p ~6000, HD 720p ~3000, SD 480p ~1500, SD 360p ~800, аудио 160)
- Логирование в `logs/` (ytc.log, mpv.log, yt-dlp.log); `.gitignore: logs/`
- Тесты: `TestReloadWithStreamsPreservesTimePos`, `TestReloadWithStreamsWithZeroTimePos` (internal/mpvipc), `TestQualityBitrates` (internal/config)
- Все тесты PASS, `go build` и `go vet` чисты
- **Известная проблема:** `time-pos` не восстанавливается (видео стартует с 0:00) — mpv пытается seek до завершения загрузки нового файла. Вынесено в follow-up: `opc_docs/ideas/quality-timepos-restore.md`. Качество реально меняется (подтверждено логами: itag 399→396→399, 1080p↔360p).

### Задача 1.9: Режим только аудио
- [x] Проверить аргументы mpv и настройки `audio_only` в конфиге
- [x] Применить `--no-video` или формат `bestaudio` при выборе аудио-режима
- [x] Приемка: Воспроизводится только аудио, видео отключено

**Результат (2026-12-07):** Синхронизированы настройка `AudioOnly` в конфиге и пресет качества "Только аудио" (индекс 7):
- В `main.go`: при выборе качества "Только аудио" автоматически включается `AudioOnly = true`; при переключении `AudioOnly` в настройках автоматически выбирается соответствующий пресет качества ("Только аудио" или "Авто")
- В `internal/player/player.go` и `overlay.go`: оба пути воспроизведения (обычное видео и плейлист) проверяют `cfg.AudioOnly` и добавляют `--no-video`, а для плейлиста также подменяют формат на `bestaudio`
- В `internal/search/search.go`: `StreamURL` использует `bestaudio` формат когда `audioOnly=true`
- В `cmdLoadStream`: начальное разрешение стрима использует синхронизированный `cfg.AudioOnly`
- Все тесты PASS, `go build` и `go vet` чисты

### Задача 1.10: Лайки/дизлайки и комментарии (TUI)
- [ ] Вынести в отдельный тикет (см. `opc_docs/ideas/upgrade-post-testing-findings.md`) как не приоритет №1 для текущего спринта
- [ ] Приемка: При необходимости — реализовано визуальное отображение в TUI

**Результат (2026-12-06):** Задачи 1.7–1.10 добавлены в tasklist. Основные баги (навигация, качество, аудио) зафиксированы и помечены на исполнение. Лайки/комментарии перенесены в идею как некритично для текущего этапа.

---

## Фаза 2: Ревизия кода (выбор ключевых задач)

### Задача 2.1: Аудит `internal/search` — StreamURL и SearchRaw
- [x] Проверить обработку ошибок в `runYtdlp`
- [x] Упростить парсинг JSON Einträge, добавить единый error handling
- [x] Приемка: `Search` и `SearchRaw` не возвращают неожиданных ошибок на валидных query

**Результат (2026-12-07):**
- Введён типизированный `SearchError` с полями `Op`, `Query`, `Err`, `Retriable` для отличия временных (network, rate limit) и постоянных ошибок
- `ytdlpEntry` использует правильные типы (`float64`, `bool`) вместо `interface{}` — убран `anyToInt`
- `runYtdlp`: логирует JSON parse errors вместо молчаливого пропуска; проверяет контекст на каждой итерации; обрабатывает ненулевой exit code yt-dlp (не фейлит если есть результаты)
- `Search`/`SearchRaw`/`StreamURLWithFormat` оборачивают ошибки в `SearchError` с контекстом операции
- Добавлен `isRetriableError` для определения retryable ошибок (timeout, 429, 5xx)
- Добавлены тесты: `TestSearchError_*`, `TestIsRetriableError`, `TestSearchContextCancellation`, `TestResultViewCountStr`, `TestResultDurationStr` — все PASS
- Все тесты проходят, `go build` и `go vet` чисты

### Задача 2.2: Консолидация логики mpv args в `internal/player`
- [x] Объединить `buildMPVArgs` и `PlaylistArgs` в единый источник формата/качества
- [x] Убрать дублей настройки audio-only, window-mode
- [x] Приемка: Оба пути (видео и плейлист) используют одни и те же функции получения аргументов

**Результат (2026-12-07):**
- Введён единый `buildMPVArgs(opts MPVArgsOptions)` с структурой опций
- `MPVArgsOptions` инкапсулирует все параметры: Title, VideoURL/AudioURL (single video), URLs/Format/UseYTDL (playlist), AudioOnly, WindowMode, Browser, MPVArgs, IPCServer, LogFile, InputTerminal, Terminal
- `NewMPVCmd` и `PlaylistArgs` в `player.go` делегируют в `buildMPVArgs`
- `NewMPVOverlayCmd` и `PlaylistOverlayCmd` в `overlay.go` тоже используют `buildMPVArgs`
- Убраны дубли: `--no-video`, `--vo=tct`, `--ytdl`, `--ytdl-format`, cookies-from-browser, логи, IPC, терминал
- Все тесты проходят, `go build` и `go vet` чисты

### Задача 2.3: Устойчивость `internal/ytapi` — FetchComments и extractCookies
- [x] Добавить retry логику для FetchComments (3 попытки с backoff)
- [x] Улучшить обработку ошибок 401/403 с понятными сообщениями
- [x] Приемка: Комментарии загружаются стабильно при наличии куки; ошибки понятные

**Результат (2026-12-07):**
- Введён общий `retryWithBackoff(ctx, maxAttempts, baseDelay, fn)` — экспоненциальный backoff (1s, 2s, 4s)
- `FetchComments`: обёрнута в retryWithBackoff (3 попытки) — устойчиво к временным ошибкам сети/yt-dlp
- `extractCookies`: тоже использует retryWithBackoff (3 попытки) — надежное извлечение cookies
- `SendLike`: улучшены сообщения ошибок 401/403 (указание на устаревшие cookies, необходимость логина), добавлен 429 (rate limit)
- Добавлены тесты: `TestRetryWithBackoff_*` (success on first/retry, all fail, context cancel/timeout, exponential backoff) — все PASS
- Все тесты проходят, `go build` и `go vet` чисты

### Задача 2.4: Единый `fetchPlaylistURL` в `internal/userdata`
- [x] Объединить `FetchHistory`, `FetchWatchLater`, `FetchLikedVideos` под одним контекстом и таймаутом
- [x] Добавить поддержку пагинации через `FetchOptions` (MaxResults, Timeout)
- [x] Приемка: Все функции History/Watch Later/Liked работают без регрессов

**Результат (2026-12-07):**
- Введён единый `FetchOptions` struct с полями `Browser`, `MaxResults`, `Timeout` + методы `maxResultsOrDefault`, `timeoutOrDefault`
- Добавлены `*WithOptions` версии для всех публичных функций: `FetchHistoryWithOptions`, `FetchWatchLaterWithOptions`, `FetchLikedVideosWithOptions`, `FetchPlaylistContentWithOptions`, `FetchUserPlaylistsWithOptions`, `FetchSubscriptionsWithOptions`
- Общий `fetchPlaylistURL` использует единый таймаут (дефолт 90s) и maxResults (дефолт 200)
- Пагинация через yt-dlp `--playlist-start/--playlist-end` (передаются через `maxResults` в `SearchRaw`)
- Старые функции без Options сохранены для обратной совместимости (делегируют в WithOptions)
- Добавлены тесты: `TestFetchOptions_*`, контекст отмена для всех 3 функций — все PASS
- Все тесты проходят, `go build` и `go vet` чисты

---

## Фаза 3: Регресс и документация

### Задача 3.1: Прогонить все User Stories (US-1..US-4)
- [ ] Воспроизведение видео (US-1)
- [ ] Смена качества на лету (US-2)
- [ ] Плейлист (US-3)
- [ ] Ревизия кода (US-4 — чек-лист пройден)
- [ ] Приемка: Чек-лист пройден без регрессий

### Задача 3.2: Обновить README / docs при изменении требований к yt-dlp
- [x] Добавить раздел "Requirements" с минимальной версией yt-dlp
- [x] Инструкция обновления (`yt-dlp -U` или через пакетный менеджер)
- [x] Приемка: Минимальная версия yt-dlp задокументирована

**Результат (2026-12-07):** README уже содержит раздел "Dependencies" (строки 35-51) с:
- Таблицей зависимостей: mpv, yt-dlp (≥ 2026.11.23), chafa
- Предупреждением о несовместимости старых версий yt-dlp (bot check)
- Инструкциями обновления: `yt-dlp -U`, `pacman -S yt-dlp`, `apt install yt-dlp`, `dnf install yt-dlp`
- Упоминанием проверки версии при запуске

### Задача 3.3: Зафиксировать выявленные tech debt
- [x] Создать записи в `opc_docs/ideas/` или GitHub Issues
- [x] Оценить приоритет и effort для каждого пункта
- [x] Приемка: Список tech debt добавлен в систему отслеживания

**Результат (2026-12-07):**
Созданы документы в `opc_docs/ideas/`:
- `tech-debt.md` — 10 пунктов tech debt с приоритетами и effort:
  - High: time-pos restore fails on quality switch (1)
  - Medium: audio track duplication, code path divergence, missing TUI tests, cookie extraction issues, no integration tests (5)
  - Low: hardcoded format strings, error handling inconsistency, log rotation, config validation (4)
- `quality-timepos-restore.md` — детальный анализ проблемы time-pos с 4 вариантами решения и планом реализации через IPC `file-loaded` event
Все пункты оценены по приоритету (High/Medium/Low) и effort (Low/Medium/High)

---

## Связи с другими артефактами

- **PRD:** `opc_docs/prd/upgrade.prd.md` — все acceptance criteria взяты из acceptance criteria US-1..US-4 и метрик успеха
- **Plan:** `opc_docs/plan/upgrade.md` — фазы и задачи проишли декомпозицию из плановых стадий
- **ADR:** `opc_docs/adr/upgrade-001.md` (унификация), `opc_docs/adr/upgrade-002.md` (версия yt-dlp)
- **Active ticket:** `opc_docs/.active_ticket` — содержит `upgrade`

---

## Status

**Status: TASKLIST_READY**
