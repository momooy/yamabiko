// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

#ifndef TRAY_LINUX_PLUGIN_H_
#define TRAY_LINUX_PLUGIN_H_

#include <flutter_linux/flutter_linux.h>

#ifdef FLUTTER_PLUGIN_IMPL
#define FLUTTER_PLUGIN_EXPORT __attribute__((visibility("default")))
#else
#define FLUTTER_PLUGIN_EXPORT
#endif

G_BEGIN_DECLS

FLUTTER_PLUGIN_EXPORT void tray_linux_plugin_register_with_registrar(
    FlPluginRegistrar* registrar);

G_END_DECLS

#endif  // TRAY_LINUX_PLUGIN_H_
