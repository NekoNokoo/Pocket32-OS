#pragma once

#include <esp_partition.h>

struct DiagnosticTrial {
  const esp_partition_t* stock = nullptr;
  uint32_t length = 0;
  bool armed = false;
  uint8_t stage = 0;
};

extern DiagnosticTrial trialResult;
