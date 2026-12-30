#pragma once
#include <pocket32/language.hpp>

#include <pocket32/device_session.hpp>

namespace pocket {

inline std::string_view bridgeStatusLabel(DeviceLink link, bool wifiConnected, bool mock) {
  switch (link) {
    case DeviceLink::online: return mock ? pocket::tr("На связи · Mock Mode") : pocket::tr("Bridge на связи");
    case DeviceLink::needsPairing: return pocket::tr("Введите код Bridge");
    case DeviceLink::waitingHello:
    case DeviceLink::authenticating:
    case DeviceLink::syncing: return pocket::tr("Подключение к Bridge");
    case DeviceLink::offline: return wifiConnected ? pocket::tr("Нет связи с Bridge") : pocket::tr("Нет подключения к Wi-Fi");
  }
  return {};
}

}  // namespace pocket
