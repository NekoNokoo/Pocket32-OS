#pragma once

#include <esp_partition.h>
#include <cstdint>

// Startup only, before other SD users. Diagnostic saves a verified image,
// Wi-Fi trial saves the entire previous slot after checking OTA history.
bool backupDiagnosticApp(const esp_partition_t* slot, uint32_t length);
