#pragma once

#include <pocket32/profile_cache.hpp>

namespace pocket {

inline constexpr size_t maxOfflineProfiles = 16;
inline constexpr size_t profileStorageSlots = 2 + 2 * maxOfflineProfiles;

enum class OfflineSelection { missing, saved, temporary };

struct OfflineProfileView {
  std::string_view id;
  std::string_view title;
};

class OfflineProfiles {
 public:
  OfflineProfiles(ProfileCacheStorage& storage, char* scratch, const yyjson_alc* allocator = nullptr)
      : storage_(storage), scratch_(scratch), allocator_(allocator) {}

  void scan();
  size_t count() const;
  bool contains(std::string_view id) const;
  std::optional<OfflineProfileView> profile(size_t index) const;
  bool save(const Profile& profile);
  OfflineSelection select(Profile& active, std::string_view id, ProfileCache& last);

 private:
  struct Entry {
    size_t bank = 0;
    uint64_t generation = 0;
    std::array<char, 65> id{};
    std::array<char, 241> title{};
  };

  ProfileCache bank(size_t number) { return {storage_, scratch_, 2 + 2 * number}; }
  void sort();
  void indexEntry(Entry& entry, const Profile& profile, uint64_t generation);

  ProfileCacheStorage& storage_;
  char* scratch_;
  const yyjson_alc* allocator_;
  std::array<Entry, maxOfflineProfiles> entries_{};
  uint64_t generation_ = 0;
  bool scanned_ = false;
};

struct ProfileWriteFailures {
  bool active = false;
  bool archive = false;
};

class PublishedProfileSave {
 public:
  ProfileWriteFailures poll(const Profile& profile, ProfileCache& active, OfflineProfiles& archive,
                            bool newSnapshot, uint32_t now);

 private:
  ProfileWriteFailures pending_;
  uint32_t lastAttempt_ = 0;
};

}  // namespace pocket
