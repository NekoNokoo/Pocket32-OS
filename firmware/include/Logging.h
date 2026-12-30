#pragma once

#include <esp_log.h>

// FrontlightManager takes the logging API from its firmware consumer.
#define LOG_INF(tag, ...) ESP_LOGI(tag, __VA_ARGS__)
#define LOG_ERR(tag, ...) ESP_LOGE(tag, __VA_ARGS__)
