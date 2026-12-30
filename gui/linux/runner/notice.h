// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

#ifndef RUNNER_NOTICE_H_
#define RUNNER_NOTICE_H_

#include <flutter_linux/flutter_linux.h>
#include <gtk/gtk.h>

// Has the desktop show what the panel asks while its window is not in front
// (lib/notice.dart): a notification, one at a time.
void notice_begin(FlBinaryMessenger* messenger, GtkWindow* window);

#endif  // RUNNER_NOTICE_H_
