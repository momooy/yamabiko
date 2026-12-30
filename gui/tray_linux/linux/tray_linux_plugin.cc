// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
//
// What the panel's tray icon is to a Linux desktop: an item on the session's bus
// (org.kde.StatusNotifierItem), and its menu (com.canonical.dbusmenu). The desktop
// draws both, if it has a place for them; the panel asks whether it does.

#include "include/tray_linux/tray_linux_plugin.h"

#include <gtk/gtk.h>

#include <string>
#include <vector>

#ifdef GDK_WINDOWING_WAYLAND
#include <gdk/gdkwayland.h>
#endif

namespace {

constexpr char kWatcher[] = "org.kde.StatusNotifierWatcher";
constexpr char kWatcherPath[] = "/StatusNotifierWatcher";
constexpr char kItem[] = "org.kde.StatusNotifierItem";
constexpr char kItemPath[] = "/StatusNotifierItem";
constexpr char kMenu[] = "com.canonical.dbusmenu";
constexpr char kMenuPath[] = "/MenuBar";

constexpr char kInterfaces[] = R"xml(<node>
<interface name="org.kde.StatusNotifierItem">
 <property name="Category" type="s" access="read"/>
 <property name="Id" type="s" access="read"/>
 <property name="Title" type="s" access="read"/>
 <property name="Status" type="s" access="read"/>
 <property name="IconName" type="s" access="read"/>
 <property name="IconPixmap" type="a(iiay)" access="read"/>
 <property name="ToolTip" type="(sa(iiay)ss)" access="read"/>
 <property name="ItemIsMenu" type="b" access="read"/>
 <property name="Menu" type="o" access="read"/>
 <method name="Activate"><arg type="i"/><arg type="i"/></method>
 <method name="SecondaryActivate"><arg type="i"/><arg type="i"/></method>
 <method name="ContextMenu"><arg type="i"/><arg type="i"/></method>
 <method name="Scroll"><arg type="i"/><arg type="s"/></method>
 <method name="ProvideXdgActivationToken"><arg type="s"/></method>
 <signal name="NewIcon"/>
 <signal name="NewToolTip"/>
</interface>
<interface name="com.canonical.dbusmenu">
 <property name="Version" type="u" access="read"/>
 <property name="TextDirection" type="s" access="read"/>
 <property name="Status" type="s" access="read"/>
 <property name="IconThemePath" type="as" access="read"/>
 <method name="GetLayout"><arg type="i"/><arg type="i"/><arg type="as"/>
  <arg type="u" direction="out"/><arg type="(ia{sv}av)" direction="out"/></method>
 <method name="GetGroupProperties"><arg type="ai"/><arg type="as"/>
  <arg type="a(ia{sv})" direction="out"/></method>
 <method name="GetProperty"><arg type="i"/><arg type="s"/>
  <arg type="v" direction="out"/></method>
 <method name="Event"><arg type="i"/><arg type="s"/><arg type="v"/><arg type="u"/></method>
 <method name="EventGroup"><arg type="a(isvu)"/><arg type="ai" direction="out"/></method>
 <method name="AboutToShow"><arg type="i"/><arg type="b" direction="out"/></method>
 <method name="AboutToShowGroup"><arg type="ai"/>
  <arg type="ai" direction="out"/><arg type="ai" direction="out"/></method>
 <signal name="LayoutUpdated"><arg type="u"/><arg type="i"/></signal>
</interface>
</node>)xml";

struct Line {
  gint32 id;
  std::string type, label;
  bool disabled;
  int checked;  // -1: it is none to be checked
};

struct {
  FlMethodChannel* channel;
  GDBusConnection* bus;
  GVariant* icon;  // a(iiay): the picture in some sizes
  std::string tip;
  std::vector<Line> menu;
  guint32 revision;
} tray;

// The picture at path as the bus has it: each size as ARGB, the highest byte
// first. In a container tray_manager gives the name among the assets alone.
GVariant* Pixmaps(const char* path) {
  g_autofree char* program = g_file_read_link("/proc/self/exe", nullptr);
  g_autofree char* folder = g_path_get_dirname(program ? program : "");
  g_autofree char* file =
      g_path_is_absolute(path)
          ? g_strdup(path)
          : g_build_filename(folder, "data/flutter_assets", path, nullptr);
  GVariantBuilder all;
  g_variant_builder_init(&all, G_VARIANT_TYPE("a(iiay)"));
  g_autoptr(GdkPixbuf) whole = gdk_pixbuf_new_from_file(file, nullptr);
  for (const int side : {22, 24, 32, 48, 64}) {
    if (whole == nullptr) break;
    g_autoptr(GdkPixbuf) scaled =
        gdk_pixbuf_scale_simple(whole, side, side, GDK_INTERP_HYPER);
    g_autoptr(GdkPixbuf) p = gdk_pixbuf_add_alpha(scaled, FALSE, 0, 0, 0);
    const guint8* from = gdk_pixbuf_read_pixels(p);
    std::vector<guint8> to;
    for (int y = 0; y < side; y++) {
      const guint8* row = from + y * gdk_pixbuf_get_rowstride(p);
      for (int x = 0; x < side; x++, row += 4) {
        to.insert(to.end(), {row[3], row[0], row[1], row[2]});
      }
    }
    g_variant_builder_add(&all, "(ii@ay)", side, side,
                          g_variant_new_fixed_array(G_VARIANT_TYPE_BYTE,
                                                    to.data(), to.size(), 1));
  }
  return g_variant_ref_sink(g_variant_builder_end(&all));
}

void Emit(const char* path, const char* interface, const char* name,
          GVariant* with) {
  if (tray.bus) {
    g_dbus_connection_emit_signal(tray.bus, nullptr, path, interface, name,
                                  with, nullptr);
  }
}

void Tell(const char* method, FlValue* with) {
  fl_method_channel_invoke_method(tray.channel, method, with, nullptr, nullptr,
                                  nullptr);
}

GVariant* ItemProperty(GDBusConnection*, const char*, const char*, const char*,
                       const char* name, GError**, gpointer) {
  const std::string is = name;
  if (is == "Category") return g_variant_new_string("Communications");
  if (is == "Id" || is == "Title") return g_variant_new_string("yamabiko");
  if (is == "Status") return g_variant_new_string("Active");
  if (is == "IconPixmap") return g_variant_ref(tray.icon);
  if (is == "ItemIsMenu") return g_variant_new_boolean(FALSE);
  if (is == "Menu") return g_variant_new_object_path(kMenuPath);
  if (is == "ToolTip") {
    return g_variant_new("(s@a(iiay)ss)", "", tray.icon, tray.tip.c_str(), "");
  }
  return g_variant_new_string("");
}

void ItemCall(GDBusConnection*, const char*, const char*, const char*,
              const char* name, GVariant* with, GDBusMethodInvocation* call,
              gpointer) {
  if (g_str_has_suffix(name, "Activate")) Tell("onTrayIconMouseDown", nullptr);
#ifdef GDK_WINDOWING_WAYLAND
  // Said before a click is: by this the window may come in front.
  GdkDisplay* display = gdk_display_get_default();
  if (g_str_equal(name, "ProvideXdgActivationToken") &&
      GDK_IS_WAYLAND_DISPLAY(display)) {
    const char* token = nullptr;
    g_variant_get(with, "(&s)", &token);
    gdk_wayland_display_set_startup_notification_id(display, token);
  }
#endif
  g_dbus_method_invocation_return_value(call, nullptr);
}

GVariant* Properties(const Line& line) {
  GVariantBuilder p;
  g_variant_builder_init(&p, G_VARIANT_TYPE_VARDICT);
  if (line.type == "separator") {
    g_variant_builder_add(&p, "{sv}", "type", g_variant_new_string("separator"));
  } else {
    g_auto(GStrv) parts = g_strsplit(line.label.c_str(), "_", -1);
    g_variant_builder_add(&p, "{sv}", "label",
                          g_variant_new_take_string(g_strjoinv("__", parts)));
    g_variant_builder_add(&p, "{sv}", "enabled",
                          g_variant_new_boolean(!line.disabled));
  }
  if (line.checked >= 0) {
    g_variant_builder_add(&p, "{sv}", "toggle-type",
                          g_variant_new_string("checkmark"));
    g_variant_builder_add(&p, "{sv}", "toggle-state",
                          g_variant_new_int32(line.checked));
  }
  return g_variant_builder_end(&p);
}

GVariant* Layout(gint32 of) {
  GVariantBuilder under, own;
  g_variant_builder_init(&under, G_VARIANT_TYPE("av"));
  g_variant_builder_init(&own, G_VARIANT_TYPE_VARDICT);
  if (of == 0) {
    g_variant_builder_add(&own, "{sv}", "children-display",
                          g_variant_new_string("submenu"));
    for (const Line& line : tray.menu) {
      g_variant_builder_add(
          &under, "v",
          g_variant_new("(i@a{sv}av)", line.id, Properties(line), nullptr));
    }
  }
  return g_variant_new("(u(ia{sv}av))", tray.revision, of, &own, &under);
}

GVariant* MenuProperty(GDBusConnection*, const char*, const char*, const char*,
                       const char* name, GError**, gpointer) {
  const std::string is = name;
  if (is == "Version") return g_variant_new_uint32(3);
  if (is == "TextDirection") return g_variant_new_string("ltr");
  if (is == "IconThemePath") return g_variant_new_strv(nullptr, 0);
  return g_variant_new_string("normal");
}

void Clicked(gint32 id, const char* what) {
  if (!g_str_equal(what, "clicked")) return;
  g_autoptr(FlValue) with = fl_value_new_map();
  fl_value_set_string_take(with, "id", fl_value_new_int(id));
  Tell("onTrayMenuItemClick", with);
}

void MenuCall(GDBusConnection*, const char*, const char*, const char*,
              const char* name, GVariant* with, GDBusMethodInvocation* call,
              gpointer) {
  const std::string is = name;
  GVariant* answer = nullptr;
  gint32 id = 0;
  if (is == "GetLayout") {
    g_variant_get_child(with, 0, "i", &id);
    answer = Layout(id);
  } else if (is == "GetGroupProperties") {
    GVariantBuilder all;
    g_variant_builder_init(&all, G_VARIANT_TYPE("a(ia{sv})"));
    g_autoptr(GVariant) asked = g_variant_get_child_value(with, 0);
    for (const Line& line : tray.menu) {
      bool wanted = g_variant_n_children(asked) == 0;  // which is for all
      for (gsize i = 0; i < g_variant_n_children(asked); i++) {
        g_variant_get_child(asked, i, "i", &id);
        wanted = wanted || id == line.id;
      }
      if (wanted) {
        g_variant_builder_add(&all, "(i@a{sv})", line.id, Properties(line));
      }
    }
    answer = g_variant_new("(a(ia{sv}))", &all);
  } else if (is == "GetProperty") {
    const char* which = nullptr;
    g_variant_get(with, "(i&s)", &id, &which);
    g_autoptr(GVariant) value = nullptr;
    for (const Line& line : tray.menu) {
      if (line.id != id) continue;
      g_autoptr(GVariant) all = g_variant_ref_sink(Properties(line));
      value = g_variant_lookup_value(all, which, nullptr);
    }
    if (value == nullptr) {
      g_dbus_method_invocation_return_error(call, G_DBUS_ERROR,
                                            G_DBUS_ERROR_INVALID_ARGS,
                                            "%d has no %s", id, which);
      return;
    }
    answer = g_variant_new("(v)", value);
  } else if (is == "Event") {
    const char* what = nullptr;
    g_variant_get(with, "(i&svu)", &id, &what, nullptr, nullptr);
    Clicked(id, what);
  } else if (is == "EventGroup") {
    GVariantIter* events = nullptr;
    const char* what = nullptr;
    g_variant_get(with, "(a(isvu))", &events);
    while (g_variant_iter_next(events, "(i&svu)", &id, &what, nullptr, nullptr)) {
      Clicked(id, what);
    }
    g_variant_iter_free(events);
    answer = g_variant_new("(ai)", nullptr);
  } else if (is == "AboutToShow") {
    answer = g_variant_new("(b)", FALSE);
  } else if (is == "AboutToShowGroup") {
    answer = g_variant_new("(aiai)", nullptr, nullptr);
  }
  g_dbus_method_invocation_return_value(call, answer);
}

// There is something that keeps the items of a tray, or another than before.
void Appeared(GDBusConnection* bus, const char*, const char*, gpointer) {
  g_dbus_connection_call(bus, kWatcher, kWatcherPath, kWatcher,
                         "RegisterStatusNotifierItem",
                         g_variant_new("(s)", kItemPath), nullptr,
                         G_DBUS_CALL_FLAGS_NONE, -1, nullptr, nullptr, nullptr);
}

void Begin() {
  tray.bus = g_bus_get_sync(G_BUS_TYPE_SESSION, nullptr, nullptr);
  if (tray.bus == nullptr) return;
  static const GDBusInterfaceVTable item = {ItemCall, ItemProperty, nullptr, {}};
  static const GDBusInterfaceVTable menu = {MenuCall, MenuProperty, nullptr, {}};
  g_autoptr(GDBusNodeInfo) all = g_dbus_node_info_new_for_xml(kInterfaces, nullptr);
  g_dbus_connection_register_object(tray.bus, kItemPath,
                                    g_dbus_node_info_lookup_interface(all, kItem),
                                    &item, nullptr, nullptr, nullptr);
  g_dbus_connection_register_object(tray.bus, kMenuPath,
                                    g_dbus_node_info_lookup_interface(all, kMenu),
                                    &menu, nullptr, nullptr, nullptr);
  g_bus_watch_name_on_connection(tray.bus, kWatcher,
                                 G_BUS_NAME_WATCHER_FLAGS_AUTO_START, Appeared,
                                 nullptr, nullptr, nullptr);
}

// Says whether the item is anywhere to be seen (isShown).
void Seen(GObject* bus, GAsyncResult* result, gpointer data) {
  g_autoptr(FlMethodCall) call = FL_METHOD_CALL(data);
  g_autoptr(GVariant) answer =
      g_dbus_connection_call_finish(G_DBUS_CONNECTION(bus), result, nullptr);
  gboolean is = FALSE;
  if (answer != nullptr) {
    g_autoptr(GVariant) value = nullptr;
    g_variant_get(answer, "(v)", &value);
    is = g_variant_get_boolean(value);
  }
  g_autoptr(FlValue) said = fl_value_new_bool(is);
  fl_method_call_respond_success(call, said, nullptr);
}

void Called(FlMethodChannel*, FlMethodCall* call, gpointer) {
  const std::string is = fl_method_call_get_name(call);
  FlValue* with = fl_method_call_get_args(call);
  const auto text = [](FlValue* of, const char* name) {
    return fl_value_get_string(fl_value_lookup_string(of, name));
  };
  if (is == "isShown" && tray.bus) {
    g_dbus_connection_call(
        tray.bus, kWatcher, kWatcherPath, "org.freedesktop.DBus.Properties",
        "Get", g_variant_new("(ss)", kWatcher, "IsStatusNotifierHostRegistered"),
        G_VARIANT_TYPE("(v)"), G_DBUS_CALL_FLAGS_NO_AUTO_START, 1000, nullptr,
        Seen, g_object_ref(call));
    return;
  }
  if (is == "setIcon") {
    if (tray.icon) g_variant_unref(tray.icon);
    tray.icon = Pixmaps(text(with, "iconPath"));
    if (tray.bus == nullptr) Begin();
    Emit(kItemPath, kItem, "NewIcon", nullptr);
  } else if (is == "setToolTip") {
    tray.tip = text(with, "toolTip");
    Emit(kItemPath, kItem, "NewToolTip", nullptr);
  } else if (is == "setContextMenu") {
    tray.menu.clear();
    FlValue* items =
        fl_value_lookup_string(fl_value_lookup_string(with, "menu"), "items");
    for (size_t i = 0; i < fl_value_get_length(items); i++) {
      FlValue* m = fl_value_get_list_value(items, i);
      FlValue* checked = fl_value_lookup_string(m, "checked");
      tray.menu.push_back(
          {static_cast<gint32>(fl_value_get_int(fl_value_lookup_string(m, "id"))),
           text(m, "type"), text(m, "label"),
           fl_value_get_bool(fl_value_lookup_string(m, "disabled")),
           checked == nullptr ? -1 : fl_value_get_bool(checked)});
    }
    Emit(kMenuPath, kMenu, "LayoutUpdated",
         g_variant_new("(ui)", ++tray.revision, 0));
  } else if (is != "isShown") {
    fl_method_call_respond_not_implemented(call, nullptr);
    return;
  }
  g_autoptr(FlValue) no = fl_value_new_bool(FALSE);
  fl_method_call_respond_success(call, no, nullptr);
}

}  // namespace

void tray_linux_plugin_register_with_registrar(FlPluginRegistrar* registrar) {
  g_autoptr(FlStandardMethodCodec) codec = fl_standard_method_codec_new();
  tray.channel =
      fl_method_channel_new(fl_plugin_registrar_get_messenger(registrar),
                            "tray_manager", FL_METHOD_CODEC(codec));
  fl_method_channel_set_method_call_handler(tray.channel, Called, nullptr,
                                            nullptr);
}
