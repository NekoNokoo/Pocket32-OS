#pragma once

#include <pocket32/profile.hpp>

namespace pocket {

enum class ProfileSlotWrite { create, replace };

class ProfileCacheStorage {
 public:
  virtual ~ProfileCacheStorage() = default;
  // An empty result means the file could not be inspected, including a missing file.
  virtual std::optional<size_t> read(size_t slot, char* data, size_t capacity) = 0;
  virtual bool write(size_t slot, std::string_view header, std::string_view json, ProfileSlotWrite mode) = 0;
};

class ProfileCache {
 public:
  static constexpr size_t bufferSize = maxProfileBytes + 24;

  ProfileCache(ProfileCacheStorage& storage, char* buffer, size_t firstSlot = 0)
      : storage_(storage), buffer_(buffer), firstSlot_(firstSlot) {}
  bool load(Profile& profile, std::string_view expectedID = {});
  bool save(const Profile& profile, uint64_t minimumGeneration = 1);
  uint64_t generation() const { return generation_; }

 private:
  struct Record {
    uint64_t generation = 0;
    std::string_view json;
    bool inspected = false;
  };

  Record read(size_t slot);
  ProfileCacheStorage& storage_;
  char* const buffer_;
  const size_t firstSlot_;
  uint64_t generation_ = 0;
  size_t active_ = 1;
  bool initialized_ = false;
};

}  // namespace pocket
