#pragma once

class __FlashStringHelper;

inline constexpr int ARDUINO_RUNNING_CORE = 0;
inline constexpr int tskIDLE_PRIORITY = 0;
inline constexpr int pdPASS = 1;

inline unsigned long millis() { return 0; }

inline int xTaskCreatePinnedToCore(void (*run)(void*), const char*, int, void* data, int, void*, int) {
  run(data);
  return pdPASS;
}

inline void vTaskDelete(void*) {}
