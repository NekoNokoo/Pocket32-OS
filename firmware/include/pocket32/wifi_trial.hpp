#pragma once
#include <pocket32/language.hpp>

#include <pocket32/shell.hpp>
#include <pocket32/trial.hpp>

namespace pocket::trial {

struct WifiTrial {
  unsigned running = 2;
  uint32_t currentState = UINT32_MAX;
  bool history = false;
  bool verified = false;
  bool copied = false;
  std::array<char, 33> project{};

  bool canCopy() const { return running < 2 && history; }
  bool pending() const { return canCopy() && currentState == 1; }
  unsigned other() const { return 1 - running; }

  ShellReadings screen() const {
    ShellReadings view{};
    view.subtitle = pocket::tr("Пробная Pocket32 Wi-Fi");
    view.footer = pocket::tr("Установка обновлений отключена");
    auto add = [&](std::string_view text) { view.rows[view.rowCount++] = text; };
    if (running > 1) {
      add(pocket::tr("Слоты не определены"));
      add(pocket::tr("Копирование пропущено"));
      return view;
    }
    add(running == 0 ? "OTA 0 · Pocket32" : "OTA 1 · Pocket32");
    if (!history) {
      add(pocket::tr("История OTA не подтверждена"));
      add(pocket::tr("Копирование пропущено"));
      return view;
    }
    add(other() == 0 ? pocket::tr("OTA 0 · предыдущий слот") : pocket::tr("OTA 1 · предыдущий слот"));
    add(project[0] ? project.data() : pocket::tr("Имя проекта недоступно"));
    add(verified ? pocket::tr("Образ прошёл проверку") : pocket::tr("Образ не подтверждён"));
    add(copied ? pocket::tr("PREV.BAK сверен со слотом") : pocket::tr("Нет сверенной копии на SD"));
    add(pending() ? pocket::tr("OTA: ожидает подтверждения") : pocket::tr("Откат не подтверждён"));
    return view;
  }
};

WifiTrial inspectAndBackup();
}  // namespace pocket::trial
