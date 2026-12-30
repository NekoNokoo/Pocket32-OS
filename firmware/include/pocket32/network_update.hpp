#pragma once

#include <cstdlib>
#include <memory>
#include <utility>

#include <pocket32/base64.hpp>
#include <pocket32/update.hpp>

namespace pocket {

inline constexpr size_t updateChunkSize = 16 * 1024;

enum class NetworkUpdateState { idle, waitingOffer, offered, receiving, ready, unavailable, invalid, memory, interrupted };

struct NetworkUpdateOffer {
  std::array<char, 65> id{};
  UpdateHeader header{};

  uint32_t packageSize() const { return uint32_t(updateHeaderSize) + readUpdate32(header.data() + 12); }
  bool operator==(const NetworkUpdateOffer& other) const { return id == other.id && header == other.header; }
};

inline uint8_t* allocateUpdate(size_t bytes) { return static_cast<uint8_t*>(std::malloc(bytes)); }
inline void releaseUpdate(uint8_t* buffer) { std::free(buffer); }

struct UpdateAllocator {
  uint8_t* (*allocate)(size_t) = allocateUpdate;
  void (*release)(uint8_t*) = releaseUpdate;
};

class UpdateMemory final : public UpdateSource {
 public:
  explicit operator bool() const { return bool(data_); }
  uint32_t size() const override { return data_ ? size_ : 0; }
  bool read(uint32_t offset, uint8_t* buffer, size_t count) override {
    if (!data_ || offset > size_ || count > size_ - offset) return false;
    std::copy_n(data_.get() + offset, count, buffer);
    return true;
  }

 private:
  friend class NetworkUpdate;
  std::unique_ptr<uint8_t, void(*)(uint8_t*)> data_{nullptr, releaseUpdate};
  uint32_t size_ = 0;
};

class NetworkUpdate {
 public:
  explicit NetworkUpdate(UpdateAllocator allocator = {}) : allocator_(allocator) {}
  NetworkUpdateState state() const { return state_; }
  const NetworkUpdateOffer& offer() const { return offer_; }
  uint32_t current() const { return current_; }
  uint32_t downloaded() const { return downloaded_; }
  uint32_t size() const { return package_.size(); }
  bool active() const {
    return state_ == NetworkUpdateState::waitingOffer || state_ == NetworkUpdateState::offered ||
           state_ == NetworkUpdateState::receiving;
  }

  void reset() { fail(NetworkUpdateState::idle); }

  void begin(uint32_t current) {
    reset();
    current_ = current;
    state_ = NetworkUpdateState::waitingOffer;
  }

  bool gotOffer(std::string_view id, std::string_view encoded) {
    if (state_ != NetworkUpdateState::waitingOffer) return false;
    const bool validID = id.size() == 64 && std::all_of(id.begin(), id.end(), [](char ch) {
      return (ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f');
    });
    if (!validID || !readBase64(encoded, offer_.header.size(), [&](size_t i, uint8_t b) {
          offer_.header[i] = b;
          return true;
        })) return fail(NetworkUpdateState::invalid);
    const auto imageSize = readUpdate32(offer_.header.data() + 12);
    if (imageSize < updateImagePrefixSize + 32 || imageSize > updateMaxImage) return fail(NetworkUpdateState::invalid);
    std::copy(id.begin(), id.end(), offer_.id.begin());
    state_ = NetworkUpdateState::offered;
    return true;
  }

  bool accept(const NetworkUpdateOffer& approved) {
    if (state_ != NetworkUpdateState::offered || !(approved == offer_)) return false;
    const auto size = offer_.packageSize();
    package_.data_ = {allocator_.allocate(size), allocator_.release};
    if (!package_.data_) return fail(NetworkUpdateState::memory);
    package_.size_ = size;
    state_ = NetworkUpdateState::receiving;
    return true;
  }

  bool gotChunk(std::string_view id, uint32_t offset, std::string_view encoded) {
    if (state_ != NetworkUpdateState::receiving) return false;
    if (id != offer_.id.data() || offset != downloaded_) return fail(NetworkUpdateState::invalid);
    const auto count = std::min<size_t>(updateChunkSize, size() - offset);
    auto* dest = package_.data_.get() + offset;
    if (!readBase64(encoded, count, [&](size_t i, uint8_t b) {
          dest[i] = b;
          return true;
        }) || (offset == 0 && !std::equal(offer_.header.begin(), offer_.header.end(), dest)))
      return fail(NetworkUpdateState::invalid);
    downloaded_ += count;
    if (downloaded_ == size()) state_ = NetworkUpdateState::ready;
    return true;
  }

  UpdateMemory take() {
    if (state_ != NetworkUpdateState::ready) return {};
    auto result = std::move(package_);
    reset();
    return result;
  }

  bool fail(NetworkUpdateState state) {
    package_ = {};
    offer_ = {};
    downloaded_ = 0;
    state_ = state;
    return false;
  }

 private:
  UpdateAllocator allocator_;
  UpdateMemory package_;
  NetworkUpdateOffer offer_;
  NetworkUpdateState state_ = NetworkUpdateState::idle;
  uint32_t current_ = 0;
  uint32_t downloaded_ = 0;
};

}  // namespace pocket
