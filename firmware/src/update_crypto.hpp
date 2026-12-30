#pragma once

#include <mbedtls/pk.h>
#include <mbedtls/sha256.h>
#include <pocket32/update.hpp>

namespace pocket {

class ReleaseCrypto final : public UpdateCrypto {
 public:
  ReleaseCrypto(const uint8_t* key, size_t size) {
    mbedtls_pk_init(&key_);
    mbedtls_sha256_init(&hash_);
    if (size != 0) {
      trusted_ = mbedtls_pk_parse_public_key(&key_, key, size) == 0 &&
                 mbedtls_pk_can_do(&key_, MBEDTLS_PK_ECDSA) && mbedtls_pk_get_bitlen(&key_) == 256;
    }
  }
  ReleaseCrypto(const ReleaseCrypto&) = delete;
  ReleaseCrypto& operator=(const ReleaseCrypto&) = delete;
  ~ReleaseCrypto() override {
    mbedtls_sha256_free(&hash_);
    mbedtls_pk_free(&key_);
  }
  bool trusted() const override { return trusted_; }
  bool signature(const UpdateHeader& header, size_t length) override {
    UpdateHash digest;
    return mbedtls_sha256(header.data(), updateSignedSize, digest.data(), 0) == 0 &&
           mbedtls_pk_verify(&key_, MBEDTLS_MD_SHA256, digest.data(), digest.size(),
                             header.data() + updateSignedSize + 1, length) == 0;
  }
  bool start() override { return mbedtls_sha256_starts(&hash_, 0) == 0; }
  bool add(const uint8_t* data, size_t count) override { return mbedtls_sha256_update(&hash_, data, count) == 0; }
  bool finish(UpdateHash& hash) override { return mbedtls_sha256_finish(&hash_, hash.data()) == 0; }
 private:
  mbedtls_pk_context key_;
  mbedtls_sha256_context hash_;
  bool trusted_ = false;
};

}  // namespace pocket
