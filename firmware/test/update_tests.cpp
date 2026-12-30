#include <pocket32/update.hpp>
#include <pocket32/network_update.hpp>

#include <algorithm>
#include <cstdlib>
#include <iostream>
#include <vector>

using namespace pocket;

void check(bool ok, const char* description) {
  if (ok) return;
  std::cerr << description << '\n';
  std::exit(1);
}

struct Bytes final : UpdateSource {
  std::vector<uint8_t> bytes;
  size_t imageReads = 0;
  bool changedOnWrite = false;
  bool failRead = false;

  uint32_t size() const override { return static_cast<uint32_t>(bytes.size()); }
  bool read(uint32_t offset, uint8_t* out, size_t count) override {
    if (failRead || offset > bytes.size() || count > bytes.size() - offset) return false;
    std::copy_n(bytes.data() + offset, count, out);
    if (offset == updateHeaderSize && count == 352 && ++imageReads == 2 && changedOnWrite) out[309] ^= 1;
    return true;
  }
};

struct Hash final : UpdateCrypto {
  UpdateHash sum{};
  bool allowSignature = true;
  bool trusted() const override { return true; }
  bool signature(const UpdateHeader&, size_t) override { return allowSignature; }
  bool start() override { sum.fill(0); return true; }
  bool add(const uint8_t* data, size_t count) override {
    for (size_t i = 0; i < count; ++i) sum[0] ^= data[i];
    return true;
  }
  bool finish(UpdateHash& result) override { result = sum; return true; }
};

struct Slot final : UpdateSlot {
  int opens = 0, commits = 0, activations = 0, aborts = 0;
  bool verifyImage = true;
  bool begin(uint32_t) override { ++opens; return true; }
  bool write(const uint8_t*, size_t) override { return true; }
  bool finish() override { ++commits; return verifyImage; }
  bool activate() override { ++activations; return true; }
  void abort() override { ++aborts; }
};

Bytes package() {
  Bytes out;
  out.bytes.resize(updateHeaderSize + 352);
  std::copy(updateMagic.begin(), updateMagic.end(), out.bytes.begin());
  out.bytes[8] = 27;
  out.bytes[12] = 96;
  out.bytes[13] = 1;
  out.bytes[48] = 1;
  out.bytes[49] = 0xa1;
  auto* image = out.bytes.data() + updateHeaderSize;
  image[0] = 0xe9;
  image[1] = 1;
  image[12] = 9;
  image[15] = 1;
  image[17] = 199;
  image[23] = 1;
  image[28] = 16;
  image[29] = 1;
  image[32] = 0x32;
  image[33] = 0x54;
  image[34] = 0xcd;
  image[35] = 0xab;
  std::copy(updateAppMagic.begin(), updateAppMagic.end(), image + updateDescriptorOffset);
  image[updateDescriptorOffset + 8] = 27;
  Hash hash;
  hash.start();
  hash.add(image, 352);
  out.bytes[16] = hash.sum[0];
  return out;
}

std::string encode64(const uint8_t* input, size_t size) {
  static constexpr char alphabet[] = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
  std::string out;
  for (size_t i = 0; i < size; i += 3) {
    const auto a = input[i];
    const auto b = i + 1 < size ? input[i + 1] : 0;
    const auto c = i + 2 < size ? input[i + 2] : 0;
    out += alphabet[a >> 2];
    out += alphabet[(a & 3) << 4 | (b >> 4)];
    out += i + 1 < size ? alphabet[(b & 15) << 2 | (c >> 6)] : '=';
    out += i + 2 < size ? alphabet[c & 63] : '=';
  }
  return out;
}

void networkTransfer() {
  const std::string id(64, 'a');
  auto source = package();
  const auto header = encode64(source.bytes.data(), updateHeaderSize);
  const auto body = encode64(source.bytes.data(), source.bytes.size());
  NetworkUpdate network;
  network.begin(26);
  check(network.gotOffer(id, header) && network.state() == NetworkUpdateState::offered &&
        network.downloaded() == 0, "offer awaits local signature approval before reading bytes");
  auto other = network.offer();
  other.id[0] = 'b';
  check(!network.accept(other) && network.state() == NetworkUpdateState::offered, "offer approval cannot be substituted");
  check(network.accept(network.offer()) && network.state() == NetworkUpdateState::receiving, "start after matching approval");
  check(!network.gotChunk(id, 1, body) && network.state() == NetworkUpdateState::invalid, "reject out of order chunk");
  network.begin(26);
  check(network.gotOffer(id, header) && network.accept(network.offer()) && network.gotChunk(id, 0, body),
        "received the exact declared package");
  auto blob = network.take();
  UpdateHeader actual{};
  check(blob && blob.size() == source.size() && blob.read(0, actual.data(), actual.size()) &&
        std::equal(actual.begin(), actual.end(), source.bytes.begin()), "handoff owns a complete immutable buffer");
  network.begin(26);
  check(network.gotOffer(id, header) && network.accept(network.offer()), "start a fresh transfer");
  source.bytes[0] ^= 1;
  check(!network.gotChunk(id, 0, encode64(source.bytes.data(), source.bytes.size())) &&
        network.state() == NetworkUpdateState::invalid, "reject a changed signed header in the first block");

  source = package();
  source.bytes.resize(2 * updateChunkSize + 13);
  const uint32_t imageBytes = source.size() - updateHeaderSize;
  for (size_t i = 0; i < 4; ++i) source.bytes[12 + i] = uint8_t(imageBytes >> (8 * i));
  const auto largeHeader = encode64(source.bytes.data(), updateHeaderSize);
  network.begin(26);
  check(network.gotOffer(id, largeHeader) && network.accept(network.offer()), "accept a multi-block package");
  for (uint32_t offset = 0; offset < source.size(); offset += updateChunkSize) {
    const auto count = std::min<size_t>(updateChunkSize, source.size() - offset);
    check(network.gotChunk(id, offset, encode64(source.bytes.data() + offset, count)) &&
          network.downloaded() == offset + count, "sequential chunks including an exact short tail");
  }
  check(network.take().size() == source.size(), "a complete multi-block download can be consumed");
  NetworkUpdate limited({[](size_t) -> uint8_t* { return nullptr; }, releaseUpdate});
  limited.begin(26);
  check(limited.gotOffer(id, largeHeader) && !limited.accept(limited.offer()) &&
        limited.state() == NetworkUpdateState::memory, "insufficient PSRAM fails before the first block");

}

int main() {
  networkTransfer();
  const UpdateLimits limits{26, 1024, 101};
  auto source = package();
  Hash hash;
  const auto checked = checkUpdate(source, hash, limits);
  check(checked.status == UpdateStatus::ready && checked.info.release == 27, "read a compatible package");
  check(checkUpdate(source, hash, {27, 1024, 101}).status == UpdateStatus::older, "reject downgrade");
  check(checkUpdate(source, hash, {26, 100, 101}).status == UpdateStatus::capacity, "test slot capacity");
  check(checkUpdate(source, hash, {26, 1024, 200}).status == UpdateStatus::incompatible, "test chip revision");
  hash.allowSignature = false;
  Slot slot;
  check(stageUpdate(source, hash, slot, limits, checked.info) == UpdateStatus::signature && slot.opens == 0,
        "signature failure cannot touch the slot");
  hash.allowSignature = true;
  auto replacement = checked.info;
  replacement.hash[1] = 1;
  check(stageUpdate(source, hash, slot, limits, replacement) == UpdateStatus::changed && slot.opens == 0,
        "explicit confirmation binds the exact digest");
  source = package();
  source.changedOnWrite = true;
  check(stageUpdate(source, hash, slot, limits, checked.info) == UpdateStatus::hash &&
        slot.opens == 1 && slot.aborts == 1 && slot.activations == 0, "SD swap during write cannot select a slot");
  source = package();
  slot.verifyImage = false;
  check(stageUpdate(source, hash, slot, limits, checked.info) == UpdateStatus::writeFailed && slot.activations == 0,
        "platform image verifier must succeed before selecting a slot");
  source = package();
  slot.verifyImage = true;
  check(stageUpdate(source, hash, slot, limits, checked.info) == UpdateStatus::staged && slot.activations == 1,
        "only a complete verified update selects the new app");
  std::cout << "Signed update format and staging failure paths passed\n";
}
