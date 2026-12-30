// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

#include "notice.h"

#include <string>

#ifdef GDK_WINDOWING_WAYLAND
#include <gdk/gdkwayland.h>
#endif

namespace {

// Where every desktop takes notifications.
constexpr char kName[] = "org.freedesktop.Notifications";
constexpr char kPath[] = "/org/freedesktop/Notifications";

struct {
  FlMethodChannel* channel;
  GtkWindow* window;
  GDBusConnection* bus;  // null: this desktop has none
  gint64 call;           // the panel's number of what is shown; 0: nothing is
  guint32 id;            // the desktop's, once it has said it
} notice;

void Close(guint32 id) {
  g_dbus_connection_call(notice.bus, kName, kPath, kName, "CloseNotification",
                         g_variant_new("(u)", id), nullptr,
                         G_DBUS_CALL_FLAGS_NONE, -1, nullptr, nullptr, nullptr);
}

void Hide() {
  if (notice.id != 0) Close(notice.id);
  notice.id = 0;
  notice.call = 0;
  gtk_window_set_urgency_hint(notice.window, FALSE);
}

// Tells the panel what was pressed, and of which call that is.
void Say(const char* what) {
  g_autofree char* said =
      g_strdup_printf("%s %" G_GINT64_FORMAT, what, notice.call);
  notice.id = 0;
  g_autoptr(FlValue) value = fl_value_new_string(said);
  fl_method_channel_invoke_method(notice.channel, "pressed", value, nullptr,
                                  nullptr, nullptr);
}

void Shown(GObject* bus, GAsyncResult* result, gpointer call) {
  g_autoptr(GVariant) answer =
      g_dbus_connection_call_finish(G_DBUS_CONNECTION(bus), result, nullptr);
  guint32 id = 0;
  if (answer != nullptr) g_variant_get(answer, "(u)", &id);
  if (GPOINTER_TO_SIZE(call) != static_cast<gsize>(notice.call)) {
    if (id != 0) Close(id);  // it was over before it was there
  } else if (id != 0) {
    notice.id = id;
  } else {
    gtk_window_set_urgency_hint(notice.window, TRUE);
  }
}

void Show(FlValue* with) {
  const auto text = [with](size_t i) {
    return fl_value_get_string(fl_value_get_list_value(with, i));
  };
  notice.call = fl_value_get_int(fl_value_get_list_value(with, 5));
  if (notice.bus == nullptr) {
    gtk_window_set_urgency_hint(notice.window, TRUE);
    return;
  }
  g_autofree char* program = g_file_read_link("/proc/self/exe", nullptr);
  g_autofree char* folder = g_path_get_dirname(program ? program : "");
  g_autofree char* icon =
      g_build_filename(folder, "data/flutter_assets/assets/icon.png", nullptr);
  g_autofree char* under = g_markup_escape_text(text(1), -1);
  const char* actions[] = {"default", "", "yes",  text(2),
                           "no",      text(3), nullptr};
  GVariantBuilder hints;
  g_variant_builder_init(&hints, G_VARIANT_TYPE_VARDICT);
  // What is urgent stays until something is said.
  g_variant_builder_add(&hints, "{sv}", "urgency", g_variant_new_byte(2));
  g_variant_builder_add(&hints, "{sv}", "desktop-entry",
                        g_variant_new_string(APPLICATION_ID));
  g_variant_builder_add(
      &hints, "{sv}", "suppress-sound",
      g_variant_new_boolean(fl_value_get_bool(fl_value_get_list_value(with, 4))));
  g_dbus_connection_call(
      notice.bus, kName, kPath, kName, "Notify",
      g_variant_new("(susss^asa{sv}i)", "yamabiko", 0, icon, text(0), under,
                    actions, &hints, 0),
      G_VARIANT_TYPE("(u)"), G_DBUS_CALL_FLAGS_NONE, -1, nullptr, Shown,
      GSIZE_TO_POINTER(notice.call));
}

void Signalled(GDBusConnection*, const char*, const char*, const char*,
               const char* name, GVariant* with, gpointer) {
  g_autoptr(GVariant) first = g_variant_get_child_value(with, 0);
  if (notice.id == 0 || !g_variant_is_of_type(first, G_VARIANT_TYPE_UINT32) ||
      g_variant_get_uint32(first) != notice.id) {
    return;
  }
  if (g_str_equal(name, "NotificationClosed")) {
    guint32 why = 0;
    g_variant_get_child(with, 1, "u", &why);
    if (why == 2) Say("later");  // whoever is here put it aside
    notice.id = 0;
    return;
  }
  const char* what = nullptr;
  g_variant_get_child(with, 1, "&s", &what);
  if (g_str_equal(name, "ActivationToken")) {
#ifdef GDK_WINDOWING_WAYLAND
    // By this the window may come in front.
    GdkDisplay* display = gdk_display_get_default();
    if (GDK_IS_WAYLAND_DISPLAY(display)) {
      gdk_wayland_display_set_startup_notification_id(display, what);
    }
#endif
  } else if (g_str_equal(name, "ActionInvoked")) {
    Say(g_str_equal(what, "default") ? "open" : what);
  }
}

void Called(FlMethodChannel*, FlMethodCall* call, gpointer) {
  Hide();
  if (g_str_equal(fl_method_call_get_name(call), "show")) {
    Show(fl_method_call_get_args(call));
  }
  fl_method_call_respond_success(call, nullptr, nullptr);
}

// One that is left is nobody's: it goes with the panel.
void Over() {
  Hide();
  if (notice.bus) g_dbus_connection_flush_sync(notice.bus, nullptr, nullptr);
}

}  // namespace

void notice_begin(FlBinaryMessenger* messenger, GtkWindow* window) {
  notice.window = window;
  notice.bus = g_bus_get_sync(G_BUS_TYPE_SESSION, nullptr, nullptr);
  if (notice.bus) {
    g_dbus_connection_signal_subscribe(notice.bus, kName, kName, nullptr, kPath,
                                       nullptr, G_DBUS_SIGNAL_FLAGS_NONE,
                                       Signalled, nullptr, nullptr);
  }
  g_autoptr(FlStandardMethodCodec) codec = fl_standard_method_codec_new();
  notice.channel = fl_method_channel_new(messenger, "yamabiko/notice",
                                         FL_METHOD_CODEC(codec));
  fl_method_channel_set_method_call_handler(notice.channel, Called, nullptr,
                                            nullptr);
  g_signal_connect(window, "destroy", G_CALLBACK(Over), nullptr);
}
