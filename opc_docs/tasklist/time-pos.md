# Tasklist Template

**Ticket:** time-pos
**Status:** TASKLIST_READY

- [x] **Task 1: Добавить event loop в Client.Open()**
  - Создать горутину `readEvents()`, читающую из scanner
  - Диспатчить `property-change` события в `eventHandlers[name]` каналы
  - Пропускать строки с `request_id` (это responses от `command()`)
  - Acceptance: goroutine запускается при Open(), корректно диспатчит события

- [x] **Task 2: Реализовать observeProperty / UnobserveProperty / WaitForProperty**
  - `observeProperty(name)` — отправка `["observe_property", reqID, name]` в mpv, регистрация канала
  - `UnobserveProperty(name)` — отправка `["unobserve_property", reqID, name]`
  - `WaitForProperty(name, timeout)` — блокировка до события или таймаута, возврат data
  - Acceptance: методы работают, WaitForProperty возвращает данные из property-change событий

- [x] **Task 3: Модифицировать ReloadWithStreams**
  - Добавить `observeProperty("file-loaded")` **до** `loadfile`
  - Добавить `WaitForProperty("file-loaded", 3s)` после `loadfile` + `audio-add`
  - Внедрить фолбэк: poll `duration` 20×100ms (макс. 2с) при таймауте события
  - Вызывать `SetProperty("time-pos", pos)` только когда файл загружен
  - Acceptance: последовательность сохранить, seek выполнять только после готовности файла

- [x] **Task 4: Обновить Close() — graceful shutdown event loop**
  - Закрыть `eventStop` канал
  - Дождаться `eventWg.Wait()` остановки goroutin
  - Acceptance: Close() не возвращать до остановки всех фоновых горутин

- [x] **Task 5: Расширить mockMPVServer — событие file-loaded с задержкой**
  - Добавить поле `fileLoadedDelay time.Duration` + `sendFileEvent bool`
  - В обработке `loadfile` запускать горутину, которая через delay помечает файл готовым и пишет `{"event": "file-loaded"}` в connection
  - Mock повторяет реальный mpv: `set_property time-pos` до готовности файла → `property unavailable`; observe/unobserve валидирует numeric id
  - Acceptance: mock может эмулировать быстрый и медленный приход события

- [x] **Task 9: Исправить time-pos restore по итогам реального mpv (логи logs/)**
  - Диагноз: `observe_property` без numeric id → `mpv: invalid parameter`; `file-loaded` — это event, а не observable property; фолбэк sleep(300ms) < ~3с реальной загрузки → `property unavailable` → позиция 0:00
  - A: `readEvents` диспатчит raw-события по полю `event` (уже было) — `ReloadWithStreams` подписан через `subscribeEvent("file-loaded")` вместо `observeProperty`
  - B: `waitForFileLoadedAndSeek` принимает raw-событие (data==nil), poll `duration>0`, затем seek; фолбэк 3с+2с
  - C: `observeProperty` шлёт `["observe_property", <id>, <name>]`, `UnobserveProperty` — `["unobserve_property", <id>]` (id хранится в `observeIDs`)
  - D: mock/тесты под реальный контракт + `TestObservePropertyRejectsMalformedCommands`
  - Acceptance: `go build ./...` и `go test ./...` зелёные; позиция восстанавливается на реальном mpv (проверка вручную)

- [x] **Task 6: Добавить unit-тесты**
  - `TestReloadWithStreamsWaitsForFileLoaded` — проверка, что seek происходит ПОСЛЕ события file-loaded
  - `TestReloadWithStreamsFallbackOnTimeout` — mock НЕ отправляет событие, проверка фолбэка на poll duration
  - `TestObserveProperty` — проверка подписки/отписки и корректной диспатчии событий
  - Acceptance: все тесты проходят, coverage не менее 80% для mpvipc

- [x] **Task 7: Запустить существующие тесты**
  - `go test ./internal/mpvipc/...` — убедиться в отсутствии регрессий
  - Acceptance: все старые тесты проходят без изменений

- [x] **Task 8: Ручное тестирование**
  - Воспроизвести видео, seek на 30с, сменить качество → проверить восстановление позиции
  - Проверить фолбэк при медленной загрузке
  - Acceptance: позиция восстанавливается ≥ 95% случаев (было ~10%)
  - *Требует реального mpv экземпляра — выполняется вручную после коммита*

## Acceptance Criteria (все пункты)

- [ ] Tasklist создан со статусом TASKLIST_READY
- [ ] Все задачи разбиты на подзадачи 1-2 часа
- [ ] Есть acceptance criteria для каждой задачи
- [ ] Ссылки на файлы корректны (plan, prd, код)
- [ ] Status: TASKLIST_READY проставлен
