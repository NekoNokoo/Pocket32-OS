set(sd_source "${POCKET32_SDFAT_DIR}/src")
file(GLOB sd_sources CONFIGURE_DEPENDS
  "${sd_source}/common/*.cpp"
  "${sd_source}/FatLib/*.cpp"
  "${sd_source}/ExFatLib/*.cpp"
  "${sd_source}/FsLib/*.cpp"
)

add_library(pocket32_test_sdfat STATIC ${sd_sources})
target_compile_features(pocket32_test_sdfat PUBLIC cxx_std_17)
target_include_directories(pocket32_test_sdfat SYSTEM PUBLIC "${sd_source}")
target_compile_definitions(pocket32_test_sdfat PUBLIC
  ENABLE_ARDUINO_FEATURES=0 ENABLE_ARDUINO_SERIAL=0 ENABLE_ARDUINO_STRING=0
  SPI_DRIVER_SELECT=3 USE_BLOCK_DEVICE_INTERFACE=1 USE_FCNTL_H=0
)
target_precompile_headers(pocket32_test_sdfat PRIVATE Arduino.h)

add_executable(firmware_vault_fat32_tests
  vault_fat32_tests.cpp
  ../../src/network_vault_crypto.cpp
  ../../src/network_vault_sd.cpp
)
target_include_directories(firmware_vault_fat32_tests PRIVATE . ../../include ../../src)
target_precompile_headers(firmware_vault_fat32_tests PRIVATE Arduino.h)
target_link_libraries(firmware_vault_fat32_tests PRIVATE pocket32_test_sdfat MbedTLS::mbedcrypto)
if(CMAKE_CXX_COMPILER_ID MATCHES "Clang|GNU")
  target_compile_options(firmware_vault_fat32_tests PRIVATE -Wall -Wextra -Wpedantic -Werror)
  if(POCKET32_SANITIZE)
    target_compile_options(firmware_vault_fat32_tests PRIVATE -fsanitize=address,undefined -fno-omit-frame-pointer)
    target_link_options(firmware_vault_fat32_tests PRIVATE -fsanitize=address,undefined)
  endif()
endif()
add_test(NAME firmware_vault_fat32 COMMAND firmware_vault_fat32_tests)
