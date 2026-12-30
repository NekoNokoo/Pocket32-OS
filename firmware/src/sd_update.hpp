#pragma once

#include <pocket32/update.hpp>

namespace pocket {

uint32_t installedUpdateRelease();
bool hasUpdateTrust();
UpdateResult inspectUpdateOffer(const UpdateHeader& header);
UpdateResult inspectUpdateSource(UpdateSource& source);
UpdateStatus installUpdateSource(UpdateSource& source, const UpdateInfo& approved, bool powerReady);
UpdateResult inspectSDUpdate();
UpdateStatus installSDUpdate(const UpdateInfo& approved, bool powerReady);
void confirmUpdateBoot(bool healthy);
void rebootIntoUpdate();

}  // namespace pocket
