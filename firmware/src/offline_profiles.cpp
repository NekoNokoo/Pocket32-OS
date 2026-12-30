#include <pocket32/offline_profiles.hpp>

#include <limits>
#include <utility>

namespace pocket {

void OfflineProfiles::indexEntry(Entry& entry, const Profile& profile, uint64_t generation) {
  generation_ = std::max(generation_, generation);
  entry.generation = generation;
  entry.id.fill(0);
  entry.title.fill(0);
  const auto id = profile.id();
  const auto title = profile.title();
  std::copy(id.begin(), id.end(), entry.id.begin());
  std::copy(title.begin(), title.end(), entry.title.begin());
}

void OfflineProfiles::sort() {
  const auto newestFirst = [](const Entry& a, const Entry& b) {
    return a.generation == b.generation ? a.bank < b.bank : a.generation > b.generation;
  };
  std::sort(entries_.begin(), entries_.end(), newestFirst);
  for (auto it = entries_.begin(); it != entries_.end() && it->generation; ++it) {
    if (std::any_of(entries_.begin(), it, [it](const Entry& previous) {
          return previous.generation && previous.id == it->id;
        })) it->generation = 0;
  }
  std::sort(entries_.begin(), entries_.end(), newestFirst);
}

void OfflineProfiles::scan() {
  generation_ = 0;
  Profile candidate(allocator_);
  for (size_t i = 0; i < entries_.size(); ++i) {
    auto& entry = entries_[i];
    entry = {};
    entry.bank = i;
    auto cache = bank(i);
    if (!cache.load(candidate)) continue;
    indexEntry(entry, candidate, cache.generation());
  }
  sort();
  scanned_ = true;
}

size_t OfflineProfiles::count() const {
  return std::count_if(entries_.begin(), entries_.end(), [](const Entry& entry) { return entry.generation != 0; });
}

bool OfflineProfiles::contains(std::string_view id) const {
  return std::any_of(entries_.begin(), entries_.end(), [id](const Entry& e) { return e.generation && e.id.data() == id; });
}

std::optional<OfflineProfileView> OfflineProfiles::profile(size_t index) const {
  if (index >= entries_.size() || !entries_[index].generation) return std::nullopt;
  return OfflineProfileView{entries_[index].id.data(), entries_[index].title.data()};
}

bool OfflineProfiles::save(const Profile& profile) {
  if (!scanned_) scan();
  if (profile.id().empty()) return false;
  // Each rediscovered bank can change both the matching entry and the oldest eviction candidate.
  for (size_t attempts = 0; attempts <= entries_.size() && generation_ < std::numeric_limits<uint64_t>::max(); ++attempts) {
    auto entry = std::find_if(entries_.begin(), entries_.end(), [&](const Entry& e) {
      return e.generation && e.id.data() == profile.id();
    });
    if (entry == entries_.end()) {
      entry = std::find_if(entries_.begin(), entries_.end(), [](const Entry& e) { return !e.generation; });
      if (entry == entries_.end()) entry = entries_.end() - 1;
    }
    auto cache = bank(entry->bank);
    Profile prior(allocator_);
    if (cache.load(prior)) {
      if (!entry->generation && prior.id() != entry->id.data()) {
        indexEntry(*entry, prior, cache.generation());
        sort();
        continue;
      }
    } else if (entry->generation) {
      return false;
    }
    if (!cache.save(profile, generation_ + 1)) return false;
    indexEntry(*entry, profile, cache.generation());
    sort();
    return true;
  }
  return false;
}

OfflineSelection OfflineProfiles::select(Profile& active, std::string_view id, ProfileCache& last) {
  if (!scanned_) scan();
  const auto entry = std::find_if(entries_.begin(), entries_.end(), [&](const Entry& e) {
    return e.generation && e.id.data() == id;
  });
  if (entry == entries_.end()) return OfflineSelection::missing;
  auto cache = bank(entry->bank);
  Profile candidate(active.allocator_);
  if (!cache.load(candidate, id)) return OfflineSelection::missing;
  const bool saved = last.save(candidate);
  std::swap(active.document_, candidate.document_);
  std::swap(active.profile_, candidate.profile_);
  return saved ? OfflineSelection::saved : OfflineSelection::temporary;
}

ProfileWriteFailures PublishedProfileSave::poll(const Profile& profile, ProfileCache& active, OfflineProfiles& archive,
                                                bool newSnapshot, uint32_t now) {
  constexpr uint32_t retryDelay = 10000;
  if (newSnapshot) pending_ = {true, true};
  else if ((!pending_.active && !pending_.archive) || now - lastAttempt_ < retryDelay) return {};
  lastAttempt_ = now;
  pending_.active = pending_.active && !active.save(profile);
  pending_.archive = pending_.archive && !archive.save(profile);
  return pending_;
}

}  // namespace pocket
