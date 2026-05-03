# AYT — Another YouTube TUI

TUI для YouTube на Go с поддержкой Sixel-превью и быстрым воспроизведением через mpv.

## Зависимости

```
sudo pacman -S go mpv yt-dlp chafa
```

`chafa` нужен для символьного fallback превью (если терминал не поддерживает Sixel).

## Установка

```fish
go mod download
make install   # → ~/.local/bin/ayt
```

## Запуск

```fish
ayt
```

## Управление

| Клавиша | Действие |
|---------|----------|
| `Enter` / `p` | Воспроизвести выбранное видео |
| `↑` / `↓` / `j` / `k` | Навигация |
| `Tab` | Открыть плейлист поиска |
| `P` | Воспроизвести весь плейлист с текущей позиции |
| `s` | Настройки |
| `q` / `Ctrl+C` | Выйти |
| `Esc` | Назад |

## Настройки (клавиша `s`)

- **Window Mode** — отдельное окно mpv (рекомендуется) или inline через `--vo=tct`
- **Audio Only** — только аудио
- **Preview** — sixel (нативные изображения) или symbols (ASCII через chafa)
- **Browser** — браузер для cookie авторизации YouTube

## Превью (Sixel)

Sixel поддерживают:
- **foot** (дефолтный терминал Hyprland) ✓
- **WezTerm** ✓
- **mlterm** ✓

Kitty и Alacritty — **не поддерживают** Sixel. Для них используется chafa symbols fallback.

## Почему зависает TUI при выходе из mpv

Проблема была в том, что `yt-dlp` вызывался **внутри** `tea.ExecProcess` — 
это блокировало TUI на время разрешения stream URL (минуты).

**Исправление**: stream URL разрешается заранее в фоновой горутине (`tea.Cmd`), 
а `tea.ExecProcess` получает уже готовый URL и запускает mpv мгновенно.

## Конфиг

`~/.config/ayt/config.yaml`:

```yaml
browser: firefox        # браузер для cookies YouTube
audio_only: false
window_mode: true       # true = отдельное окно, false = inline (--vo=tct)
kitty_graphics: false   # true = Sixel превью, false = chafa symbols
max_results: 20
mpv_args: []
```
