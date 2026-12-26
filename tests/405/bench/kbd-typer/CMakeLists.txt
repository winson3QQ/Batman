# tests/405/bench/kbd-typer — a TEST firmware for the RP2040 keyboard controller of the signing host (#405 B signing
# host, bench row KO-1). It is a USB keyboard that types a marker on its own, under a test VID/PID, to show that the
# built-in-keyboard udev rule (KB-1) blocks the port, not an ID. Never put it on a keyboard someone uses.
# Build: PICO_SDK_PATH=<pico-sdk 2.x> cmake -S . -B build && cmake --build build   ->  build/kbd-typer.uf2
cmake_minimum_required(VERSION 3.13)
include($ENV{PICO_SDK_PATH}/external/pico_sdk_import.cmake)
project(kbd_typer C CXX ASM)
pico_sdk_init()
add_executable(kbd-typer main.c usb_descriptors.c)
target_include_directories(kbd-typer PRIVATE ${CMAKE_CURRENT_LIST_DIR})
target_link_libraries(kbd-typer PRIVATE pico_stdlib tinyusb_device tinyusb_board)
pico_add_extra_outputs(kbd-typer)
