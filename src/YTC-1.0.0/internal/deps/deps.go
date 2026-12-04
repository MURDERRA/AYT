// Package deps проверяет наличие и версии внешних зависимостей (yt-dlp, mpv)
// при старте приложения.
package deps

import (
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// MinYTDLPVersion — минимальная рекомендуемая версия yt-dlp.
// На версиях старше YouTube отклоняет запросы с ошибкой
// "The page needs to be reloaded" / "Sign in to confirm you're not a bot"
// при извлечении stream URL (yt-dlp -g).
const MinYTDLPVersion = "2026.11.23"

// CheckYTDLP возвращает версию установленного yt-dlp и признак того,
// что она не ниже MinYTDLPVersion.
func CheckYTDLP(ctx context.Context) (version string, ok bool, err error) {
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	out, err := exec.CommandContext(cctx, "yt-dlp", "--version").Output()
	if err != nil {
		if execErr, ok2 := err.(*exec.Error); ok2 {
			return "", false, fmt.Errorf("yt-dlp не найден в PATH: %w", execErr)
		}
		return "", false, fmt.Errorf("yt-dlp --version: %w", err)
	}

	version = strings.TrimSpace(string(out))
	// Версия может быть вида "2026.11.23" или "2026.11.23.12345" (nightly).
	base := version
	if idx := strings.IndexAny(base, "+"); idx >= 0 {
		base = base[:idx]
	}
	return version, VersionAtLeast(base, MinYTDLPVersion), nil
}

// Warning возвращает предупреждение, если версия yt-dlp ниже минимальной,
// иначе пустую строку. Если yt-dlp не найден — возвращает ошибку.
func Warning(ctx context.Context) (string, error) {
	version, ok, err := CheckYTDLP(ctx)
	if err != nil {
		return "", err
	}
	if !ok {
		return fmt.Sprintf(
			"⚠ yt-dlp версии %s устарел: воспроизведение видео может не работать "+
				"(ошибка \"The page needs to be reloaded\"). Обновите до версии ≥ %s: yt-dlp -U",
			version, MinYTDLPVersion), nil
	}
	return "", nil
}

// ParseVersion разбирает строку версии вида "2026.11.23" (или с суффиксом
// ".12345" для nightly) в срез чисел. Возвращает ошибку при некорректном формате.
func ParseVersion(s string) ([]int, error) {
	s = strings.TrimSpace(s)
	if idx := strings.IndexAny(s, "+-"); idx >= 0 {
		s = s[:idx]
	}
	parts := strings.Split(s, ".")
	out := make([]int, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			return nil, fmt.Errorf("пустая часть версии в %q", s)
		}
		n, err := strconv.Atoi(p)
		if err != nil {
			return nil, fmt.Errorf("некорректная версия %q: %w", s, err)
		}
		out = append(out, n)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("пустая версия")
	}
	return out, nil
}

// VersionAtLeast сравнивает две версии вида "YYYY.MM.DD". Возвращает true,
// если v >= min. Лишние части (например nightly-суффикс .12345) игнорируются
// при сравнении — сравниваются только первые len(min) частей v.
func VersionAtLeast(v, min string) bool {
	vp, err1 := ParseVersion(v)
	mp, err2 := ParseVersion(min)
	if err1 != nil || err2 != nil {
		// Не смогли распарсить — считаем, что версия не подходит.
		return false
	}
	for i := 0; i < len(mp); i++ {
		var vi int
		if i < len(vp) {
			vi = vp[i]
		}
		if vi < mp[i] {
			return false
		}
		if vi > mp[i] {
			return true
		}
	}
	return true
}
