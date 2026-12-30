#include "update_crypto.hpp"

#include <charconv>
#include <fstream>
#include <iostream>
#include <iterator>
#include <string>
#include <string_view>
#include <vector>

namespace {
class FilePackage final : public pocket::UpdateSource {
 public:
  explicit FilePackage(const char* path) : file_(path, std::ios::binary | std::ios::ate) {
    const auto length = file_.tellg();
    if (length > 0 && length <= static_cast<std::streamoff>(pocket::updateMaxImage + pocket::updateHeaderSize)) {
      size_ = static_cast<uint32_t>(length);
    }
  }
  uint32_t size() const override { return size_; }
  bool read(uint32_t offset, uint8_t* buffer, size_t count) override {
    return bool(file_.seekg(offset).read(reinterpret_cast<char*>(buffer), static_cast<std::streamsize>(count)));
  }
 private:
  std::ifstream file_;
  uint32_t size_ = 0;
};

enum class SlotFault { none, begin, write, finish, activate };

struct TestSlot final : pocket::UpdateSlot {
  explicit TestSlot(SlotFault fault = SlotFault::none) : fault(fault) {}

  bool begin(uint32_t size) override {
    calls += 'B';
    expectedSize = size;
    return fault != SlotFault::begin;
  }
  bool write(const uint8_t* data, size_t count) override {
    if (calls.empty() || calls.back() != 'W') calls += 'W';
    if (fault == SlotFault::write && (!image.empty() || count == expectedSize)) return false;
    image.insert(image.end(), data, data + count);
    return true;
  }
  bool finish() override {
    calls += 'F';
    return fault != SlotFault::finish;
  }
  bool activate() override {
    calls += 'A';
    selected = fault != SlotFault::activate;
    return selected;
  }
  void abort() override { calls += 'X'; }

  const SlotFault fault;
  uint32_t expectedSize = 0;
  bool selected = false;
  std::string calls;
  std::vector<uint8_t> image;
};

bool checkStaging(FilePackage& package, pocket::ReleaseCrypto& crypto, pocket::UpdateLimits limits,
                  const pocket::UpdateInfo& approved) {
  using pocket::UpdateStatus;
  std::vector<uint8_t> expected(approved.imageSize);
  if (!package.read(pocket::updateHeaderSize, expected.data(), expected.size())) return false;

  TestSlot success;
  if (pocket::stageUpdate(package, crypto, success, limits, approved) != UpdateStatus::staged ||
      success.calls != "BWFA" || !success.selected || success.expectedSize != expected.size() || success.image != expected) {
    std::cerr << "staging did not verify and select the identical image: " << success.calls << '\n';
    return false;
  }

  const struct { SlotFault fault; std::string_view calls; } failures[] = {
      {SlotFault::begin, "B"}, {SlotFault::write, "BWX"}, {SlotFault::finish, "BWF"}, {SlotFault::activate, "BWFA"},
  };
  for (const auto& failure : failures) {
    TestSlot slot(failure.fault);
    if (pocket::stageUpdate(package, crypto, slot, limits, approved) != UpdateStatus::writeFailed ||
        slot.calls != failure.calls || slot.selected) {
      std::cerr << "slot failure expected " << failure.calls << " without a selection, got " << slot.calls << '\n';
      return false;
    }
  }
  return true;
}

template <typename Number>
bool parseNumber(std::string_view text, Number& value) {
  const auto end = text.data() + text.size();
  const auto parsed = std::from_chars(text.data(), end, value);
  return parsed.ec == std::errc{} && parsed.ptr == end;
}
}  // namespace

int main(int argc, char** argv) {
  pocket::UpdateLimits limits{0, pocket::updateMaxImage, 0};
  if ((argc != 5 && argc != 6) || !parseNumber(argv[3], limits.currentRelease) ||
      !parseNumber(argv[4], limits.chipRevision) || (argc == 6 && std::string_view(argv[5]) != "--stage")) return 1;
  std::ifstream keyFile(argv[2], std::ios::binary);
  if (!keyFile) return 1;
  std::vector<uint8_t> key{std::istreambuf_iterator<char>(keyFile), {}};
  key.push_back(0);
  pocket::ReleaseCrypto crypto(key.data(), key.size());
  FilePackage package(argv[1]);
  const auto result = pocket::checkUpdate(package, crypto, limits);
  if (result.status == pocket::UpdateStatus::ready) {
    return argc == 5 || checkStaging(package, crypto, limits, result.info) ? 0 : 1;
  }
  if (result.status == pocket::UpdateStatus::signature) {
    std::cerr << "invalid signature\n";
    return 2;
  }
  if (result.status == pocket::UpdateStatus::hash) {
    std::cerr << "invalid image hash\n";
    return 3;
  }
  std::cerr << "firmware rejected the package with status " << int(result.status) << '\n';
  return 1;
}
