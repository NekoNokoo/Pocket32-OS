#include <pocket32/bridge_setup.hpp>

#include <memory>
#include <yyjson.h>

namespace pocket {
namespace {

std::string_view setupField(yyjson_val* object, const char* name) {
  const auto* value = yyjson_obj_get(object, name);
  return yyjson_is_str(value) ? std::string_view(yyjson_get_str(value), yyjson_get_len(value)) : std::string_view{};
}

int hexDigit(char c) {
  if (c >= '0' && c <= '9') return c - '0';
  if (c >= 'a' && c <= 'f') return c - 'a' + 10;
  if (c >= 'A' && c <= 'F') return c - 'A' + 10;
  return -1;
}

}  // namespace

bool parseBridgeSetup(std::string_view document, NetworkSettings& settings) {
  if (document.empty() || document.size() > bridgeSetupMaxBytes) return false;
  std::unique_ptr<yyjson_doc, decltype(&yyjson_doc_free)> parsed(yyjson_read(document.data(), document.size(), 0), &yyjson_doc_free);
  if (!parsed) return false;
  auto* root = yyjson_doc_get_root(parsed.get());
  if (!yyjson_is_obj(root) || yyjson_obj_size(root) != 5) return false;
  const auto* version = yyjson_obj_get(root, "v");
  const auto* port = yyjson_obj_get(root, "port");
  const auto host = setupField(root, "host");
  const auto ca = setupField(root, "ca");
  const auto fingerprint = setupField(root, "pin");
  const auto ip = parseBridgeIpv4(host);
  if (!yyjson_is_uint(version) || yyjson_get_uint(version) != 1 || !yyjson_is_uint(port) ||
      yyjson_get_uint(port) == 0 || yyjson_get_uint(port) > 65535 || !ip ||
      ca.size() >= sizeof(settings.ca) || ca.find('\0') != ca.npos ||
      ca.find("-----BEGIN CERTIFICATE-----") == ca.npos || ca.find("-----END CERTIFICATE-----") == ca.npos ||
      fingerprint.size() != settings.pin.size() * 2) return false;
  decltype(settings.pin) pin{};
  for (size_t i = 0; i < pin.size(); ++i) {
    const auto high = hexDigit(fingerprint[i * 2]);
    const auto low = hexDigit(fingerprint[i * 2 + 1]);
    if (high < 0 || low < 0) return false;
    pin[i] = uint8_t(high * 16 + low);
  }
  std::fill(std::begin(settings.host), std::end(settings.host), '\0');
  std::fill(std::begin(settings.ca), std::end(settings.ca), '\0');
  std::copy(host.begin(), host.end(), settings.host);
  std::copy(ca.begin(), ca.end(), settings.ca);
  settings.ip = *ip;
  settings.port = uint16_t(yyjson_get_uint(port));
  settings.pin = pin;
  return true;
}

}  // namespace pocket
