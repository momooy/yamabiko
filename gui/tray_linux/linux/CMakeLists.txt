cmake_minimum_required(VERSION 3.13)
project(tray_linux LANGUAGES CXX)

add_library(tray_linux_plugin SHARED "tray_linux_plugin.cc")
apply_standard_settings(tray_linux_plugin)
set_target_properties(tray_linux_plugin PROPERTIES CXX_VISIBILITY_PRESET hidden)
target_compile_definitions(tray_linux_plugin PRIVATE FLUTTER_PLUGIN_IMPL)
target_include_directories(tray_linux_plugin INTERFACE "${CMAKE_CURRENT_SOURCE_DIR}/include")
target_link_libraries(tray_linux_plugin PRIVATE flutter PkgConfig::GTK)
