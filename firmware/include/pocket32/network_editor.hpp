#pragma once

#include <pocket32/keyboard.hpp>

#include <cstdio>
#include <optional>

namespace pocket {

inline std::optional<unsigned> networkDecimal(std::string_view text, unsigned limit) {
  if (text.empty() || text.size() > 5) return std::nullopt;
  unsigned value = 0;
  for (char digit : text) {
    if (digit < '0' || digit > '9') return std::nullopt;
    value = value * 10 + unsigned(digit - '0');
  }
  return value <= limit ? std::optional<unsigned>(value) : std::nullopt;
}

inline std::optional<std::array<uint8_t, 4>> parseBridgeIpv4(std::string_view text) {
  std::array<uint8_t, 4> ip{};
  for (size_t i = 0; i < ip.size(); ++i) {
    const auto dot = text.find('.');
    if ((dot == text.npos) != (i == ip.size() - 1)) return std::nullopt;
    const auto part = text.substr(0, dot);
    if (part.size() > 3 || (part.size() > 1 && part.front() == '0')) return std::nullopt;
    const auto octet = networkDecimal(part, 255);
    if (!octet) return std::nullopt;
    ip[i] = uint8_t(*octet);
    if (dot != text.npos) text.remove_prefix(dot + 1);
  }
  return ip[0] > 0 && ip[0] < 224 ? std::optional(ip) : std::nullopt;
}

inline std::optional<uint16_t> parseBridgePort(std::string_view text) {
  const auto value = networkDecimal(text, 65535);
  return value && *value ? std::optional<uint16_t>(uint16_t(*value)) : std::nullopt;
}

inline bool validWifiSsid(std::string_view text) {
  return !text.empty() && text.size() <= 32 && text.find('\0') == text.npos;
}

inline bool validWifiPassword(std::string_view text) {
  if (text.empty()) return true;
  if (text.size() >= 8 && text.size() <= 63) return text.find('\0') == text.npos;
  return text.size() == 64 && std::all_of(text.begin(), text.end(), [](char c) {
    return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F');
  });
}

enum class NetworkField { ssid, password, host, port };
enum class NetworkStep { invalid, more, complete };

class NetworkEditor {
 public:
  void openWifi(std::string_view ssid) {
    cancel();
    field_ = NetworkField::ssid;
    keyboard_.start(KeyboardMode::text, ssid);
  }

  void openAddress(std::string_view host, uint16_t port) {
    cancel();
    field_ = NetworkField::host;
    port_ = port;
    keyboard_.start(KeyboardMode::text, host, KeyboardPage::digits);
  }

  void cancel() { keyboard_.clear(); first_.fill('\0'); }
  Keyboard& keyboard() { return keyboard_; }
  NetworkField field() const { return field_; }
  std::string_view first() const { return first_.data(); }

  bool ready() const {
    const auto value = keyboard_.value();
    switch (field_) {
      case NetworkField::ssid: return validWifiSsid(value);
      case NetworkField::password: return validWifiPassword(value);
      case NetworkField::host: return parseBridgeIpv4(value).has_value();
      case NetworkField::port: return parseBridgePort(value).has_value();
    }
    return false;
  }

  NetworkStep next() {
    if (!ready()) return NetworkStep::invalid;
    if (field_ == NetworkField::port || field_ == NetworkField::password) return NetworkStep::complete;
    const auto value = keyboard_.value();
    std::copy(value.begin(), value.end(), first_.begin());
    if (field_ == NetworkField::ssid) {
      field_ = NetworkField::password;
      keyboard_.start(KeyboardMode::password);
    } else {
      field_ = NetworkField::port;
      char port[6]{};
      std::snprintf(port, sizeof(port), "%u", unsigned(port_));
      keyboard_.start(KeyboardMode::text, port, KeyboardPage::digits);
    }
    return NetworkStep::more;
  }

 private:
  Keyboard keyboard_{KeyboardMode::text};
  std::array<char, 33> first_{};
  NetworkField field_ = NetworkField::ssid;
  uint16_t port_ = 0;
};

}  // namespace pocket
