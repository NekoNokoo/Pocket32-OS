#pragma once

#include <pocket32/network_vault.hpp>

namespace pocket {

inline constexpr char bridgeSetupPath[] = "/pocket32-setup.json";
inline constexpr size_t bridgeSetupMaxBytes = 8192;

constexpr bool canImportBridgeSetup(bool mounted, bool hasSavedSettings, bool vaultBusy, std::string_view token) {
  return mounted && !hasSavedSettings && !vaultBusy && token.empty();
}

bool parseBridgeSetup(std::string_view document, NetworkSettings& settings);

}  // namespace pocket
