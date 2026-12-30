#pragma once
#include <pocket32/language.hpp>

#include <array>
#include <optional>
#include <string_view>

#include <pocket32/quick_settings.hpp>

namespace pocket {

enum class ShellScreen {
  home, dashboards, applications, scripts, media, profiles, profilePages, connections, hosts, settings, system, updates, recovery
};

constexpr ShellScreen safeBootScreen(ShellScreen requested) {
  if (requested == ShellScreen::dashboards || requested == ShellScreen::settings) return requested;
  return ShellScreen::recovery;
}

struct ShellSection {
  ShellScreen screen;
  std::string_view label;
};

inline constexpr std::array<ShellSection, 9> shellSections{{
    {ShellScreen::dashboards, "Панели"},
    {ShellScreen::applications, "Приложения"},
    {ShellScreen::scripts, "Сценарии"},
    {ShellScreen::media, "Медиа"},
    {ShellScreen::profiles, "Профили"},
    {ShellScreen::connections, "Подключения"},
    {ShellScreen::settings, "Настройки"},
    {ShellScreen::system, "О системе"},
    {ShellScreen::updates, "Обновления"},
}};

inline std::string_view shellTitle(ShellScreen screen) {
  if (screen == ShellScreen::profilePages) return pocket::tr("Страницы профиля");
  if (screen == ShellScreen::hosts) return pocket::tr("Компьютеры");
  if (screen == ShellScreen::recovery) return pocket::tr("Безопасный режим");
  for (const auto section : shellSections) if (section.screen == screen) return tr(section.label.data());
  return "Pocket32 OS";
}

constexpr bool shellContains(Rect rect, Point point) {
  return point.x >= rect.x && point.x < rect.x + rect.width &&
         point.y >= rect.y && point.y < rect.y + rect.height;
}

constexpr Rect shellHomeTile(Orientation orientation, size_t index) {
  const int w = (logicalWidth(orientation) - 2 * eink::margin - eink::gap) / 2;
  return {eink::margin + int(index % 2) * (w + eink::gap), 88 + int(index / 2) * 62, w, 50};
}

constexpr std::optional<ShellScreen> shellHomeTap(Orientation orientation, Point point) {
  for (size_t index = 0; index < shellSections.size(); ++index)
    if (shellContains(shellHomeTile(orientation, index), point)) return shellSections[index].screen;
  return std::nullopt;
}

constexpr Rect shellHomeButton(Orientation orientation) {
  return {logicalWidth(orientation) - eink::margin - 104, 14, 104, 42};
}

inline constexpr int shellRowsTop = 119;
inline constexpr int shellRowHeight = 46;
inline constexpr size_t shellMaxRows = (panelWidth - shellRowsTop - 66) / shellRowHeight;

constexpr size_t shellRowsPerPage(Orientation orientation) {
  return (logicalHeight(orientation) - shellRowsTop - 66) / shellRowHeight;
}

constexpr Rect shellListRow(Orientation orientation, size_t index) {
  return {eink::margin, shellRowsTop + int(index) * shellRowHeight,
          logicalWidth(orientation) - 2 * eink::margin, shellRowHeight};
}

constexpr std::optional<size_t> shellListTap(Orientation orientation, Point point) {
  for (size_t row = 0; row < shellRowsPerPage(orientation); ++row)
    if (shellContains(shellListRow(orientation, row), point)) return row;
  return std::nullopt;
}

constexpr Rect shellPageButton(Orientation orientation, bool next) {
  constexpr int w = 108;
  return {next ? logicalWidth(orientation) - eink::margin - w : eink::margin,
          logicalHeight(orientation) - 59, w, 44};
}

constexpr Rect shellConnectionButton(Orientation orientation, size_t index) {
  const int w = (logicalWidth(orientation) - 2 * eink::margin - 2 * eink::gap) / 3;
  return {eink::margin + int(index) * (w + eink::gap), 290, w, 48};
}

constexpr Rect shellActionButton(Orientation orientation, bool split = false, bool secondary = false) {
  const int inner = logicalWidth(orientation) - 2 * eink::margin;
  const int width = split ? (inner - eink::gap) / 2 : inner;
  return {eink::margin + (secondary ? width + eink::gap : 0), logicalHeight(orientation) - 128, width, 46};
}

enum class SystemAction { none, restart, clock };

constexpr SystemAction shellSystemTap(Orientation orientation, Point point, bool clockAvailable) {
  if (shellContains(shellActionButton(orientation, clockAvailable), point)) return SystemAction::restart;
  if (clockAvailable && shellContains(shellActionButton(orientation, true, true), point)) return SystemAction::clock;
  return SystemAction::none;
}

enum class RecoveryAction { none, dashboards, restart };

constexpr RecoveryAction recoveryTap(Orientation orientation, Point point) {
  if (shellContains(shellActionButton(orientation, true), point)) return RecoveryAction::dashboards;
  if (shellContains(shellActionButton(orientation, true, true), point)) return RecoveryAction::restart;
  return RecoveryAction::none;
}

constexpr int shellSwipe(Point first, Point last) {
  const int dy = last.y - first.y;
  const int dx = last.x - first.x;
  const int distance = std::max(dy, -dy);
  if (distance < 32 || distance <= std::max(dx, -dx)) return 0;
  return dy < 0 ? 1 : -1;
}

class ShellNavigation {
 public:
  ShellScreen screen() const { return screen_; }
  bool system() const { return screen_ != ShellScreen::dashboards; }
  size_t page() const { return page_; }
  size_t first(Orientation orientation) const { return page_ * shellRowsPerPage(orientation); }

  static constexpr size_t pages(size_t items, Orientation orientation) {
    const auto fit = shellRowsPerPage(orientation);
    return items == 0 ? 1 : ((items - 1) / fit) + 1;
  }

  void open(ShellScreen screen) {
    screen_ = screen;
    page_ = 0;
  }

  bool clamp(size_t items, Orientation orientation) {
    const auto last = pages(items, orientation) - 1;
    if (page_ <= last) return false;
    page_ = last;
    return true;
  }

  bool move(int direction, size_t items, Orientation orientation) {
    if (direction > 0 && page_ + 1 < pages(items, orientation)) {
      ++page_;
      return true;
    }
    if (direction < 0 && page_ > 0) {
      --page_;
      return true;
    }
    return false;
  }

 private:
  ShellScreen screen_ = ShellScreen::home;
  size_t page_ = 0;
};

struct ShellReadings {
  std::string_view subtitle;
  std::string_view footer;
  std::string_view primary;
  std::string_view secondary;
  std::array<std::string_view, shellMaxRows> rows{};
  size_t rowCount = 0;
  size_t itemCount = 0;
  std::optional<size_t> selected;
  bool list = false;
  bool connectionControls = false;
};

inline ShellReadings recoveryReadings() {
  ShellReadings readings{};
  readings.subtitle = pocket::tr("Встроенный профиль");
  readings.rows[readings.rowCount++] = pocket::tr("Без доступа к microSD и Wi-Fi");
  readings.rows[readings.rowCount++] = pocket::tr("Для выхода отпустите правую кнопку");
  readings.primary = pocket::tr("Панели");
  readings.secondary = pocket::tr("Перезапустить");
  return readings;
}

void renderShell(MonoFrame& frame, Orientation orientation, const ShellNavigation& shell, const ShellReadings& readings);

}  // namespace pocket
