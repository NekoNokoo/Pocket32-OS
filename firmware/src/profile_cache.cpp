#include <pocket32/profile_cache.hpp>

#include <cstdlib>
#include <limits>
#include <memory>
#include <utility>
#include <yyjson.h>

namespace pocket {
namespace {
using Text = std::string_view;
constexpr Text magic = "P32C";
constexpr uint32_t version = 1;
constexpr size_t headerSize = ProfileCache::bufferSize - maxProfileBytes;
constexpr size_t crcOffset = 20;

uint64_t readLE(Text bytes) {
  uint64_t value = 0;
  for (size_t i = 0; i < bytes.size(); ++i) value |= uint64_t(uint8_t(bytes[i])) << (i * 8);
  return value;
}

void putLE(char* out, size_t count, uint64_t value) {
  for (size_t i = 0; i < count; ++i) out[i] = static_cast<char>(uint8_t(value >> (i * 8)));
}

uint32_t checksum(Text header, Text body) {
  uint32_t crc = 0xffffffffu;
  for (const auto part : {header, body}) {
    for (unsigned char byte : part) {
      crc ^= byte;
      for (int bit = 0; bit < 8; ++bit) crc = (crc >> 1) ^ (0xedb88320u & (0u - (crc & 1u)));
    }
  }
  return ~crc;
}
}  // namespace

ProfileCache::Record ProfileCache::read(size_t slot) {
  const auto used = storage_.read(firstSlot_ + slot, buffer_, bufferSize);
  if (!used) return {};
  const Record invalid{0, {}, true};
  if (*used <= headerSize || *used > bufferSize) return invalid;
  const Text header(buffer_, headerSize), body(buffer_ + headerSize, *used - headerSize);
  if (header.substr(0, 4) != magic || readLE(header.substr(4, 4)) != version ||
      readLE(header.substr(16, 4)) != body.size() || checksum(header.substr(0, crcOffset), body) !=
          readLE(header.substr(crcOffset, 4))) return invalid;
  const auto generation = readLE(header.substr(8, 8));
  return generation ? Record{generation, body, true} : invalid;
}

bool ProfileCache::load(Profile& profile, Text expectedID) {
  initialized_ = true;
  generation_ = 0;
  active_ = 1;
  const auto first = read(0).generation;
  const auto second = read(1).generation;
  const size_t newest = second > first ? 1 : 0;
  Profile candidate(profile.allocator_);
  for (const auto slot : {newest, 1 - newest}) {
    const auto record = read(slot);
    if (!record.generation || candidate.load(record.json) != ProfileError::none ||
        (!expectedID.empty() && candidate.id() != expectedID)) continue;
    std::swap(profile.document_, candidate.document_);
    std::swap(profile.profile_, candidate.profile_);
    generation_ = record.generation;
    active_ = slot;
    return true;
  }
  return false;
}

bool ProfileCache::save(const Profile& profile, uint64_t minimumGeneration) {
  if (!initialized_ || !profile.profile_ || generation_ == std::numeric_limits<uint64_t>::max()) return false;
  if (!generation_) {
    // Reads that failed at boot may work now. Establish the latest usable copy before preparing its replacement.
    Profile prior(profile.allocator_);
    load(prior);
    if (generation_ == std::numeric_limits<uint64_t>::max()) return false;
  }
  const auto* allocator = profile.allocator_;
  const auto release = [allocator](char* data) {
    if (allocator) allocator->free(allocator->ctx, data);
    else std::free(data);
  };
  size_t size = 0;
  const std::unique_ptr<char, decltype(release)> encoded(
      yyjson_val_write_opts(profile.profile_, YYJSON_WRITE_NOFLAG, allocator, &size, nullptr), release);
  if (!encoded || !size || size > maxProfileBytes) return false;
  const Text json(encoded.get(), size);
  size_t previousSlot = active_;
  auto previousGeneration = generation_;
  if (generation_) {
    const auto existing = read(active_);
    if (existing.generation == generation_) {
      if (existing.json == json) return true;
    } else {
      // Recheck both slots before choosing which one can be safely overwritten.
      Profile fallback(allocator);
      ProfileCache recovered(storage_, buffer_, firstSlot_);
      if (!recovered.load(fallback)) return false;
      previousSlot = recovered.active_;
      previousGeneration = std::max(generation_, recovered.generation_);
      if (previousGeneration == std::numeric_limits<uint64_t>::max()) return false;
    }
  }

  std::array<char, headerSize> header{};
  std::copy(magic.begin(), magic.end(), header.begin());
  const auto next = std::max(previousGeneration + 1, minimumGeneration);
  putLE(header.data() + 4, 4, version);
  putLE(header.data() + 8, 8, next);
  putLE(header.data() + 16, 4, size);
  putLE(header.data() + crcOffset, 4, checksum(Text(header.data(), crcOffset), json));
  const size_t slot = 1 - previousSlot;
  auto mode = ProfileSlotWrite::replace;
  if (!previousGeneration) {
    const auto target = read(slot);
    if (target.generation) {
      Profile prior(allocator);
      const auto error = prior.load(target.json);
      if (error == ProfileError::none || error == ProfileError::memory) return false;
    }
    if (!target.inspected) mode = ProfileSlotWrite::create;
  }
  if (!storage_.write(firstSlot_ + slot, Text(header.data(), header.size()), json, mode)) return false;
  const auto written = read(slot);
  if (written.generation != next || written.json != json) return false;
  generation_ = next;
  active_ = slot;
  return true;
}
}  // namespace pocket
