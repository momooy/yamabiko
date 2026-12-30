// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
//
// The panel on a Linux desktop: one window. Another start of it brings that one
// back, wherever it is, and ends.

#include <flutter_linux/flutter_linux.h>
#include <gtk/gtk.h>

#include <algorithm>

#include "flutter/generated_plugin_registrant.h"
#include "notice.h"

namespace {

// What the engine draws in, inside of the window.
GtkWidget* Drawn(GtkWidget* in) {
  while (GTK_IS_CONTAINER(in)) {
    g_autoptr(GList) inside = gtk_container_get_children(GTK_CONTAINER(in));
    if (inside == nullptr) break;
    in = GTK_WIDGET(inside->data);
  }
  return in;
}

// A window that is shown again has another surface on Wayland. The engine moves
// to it when what it draws in is given its place, which it has already: without
// this the window is black.
gboolean Mapped(GtkWidget* window) {
  gtk_widget_queue_resize(Drawn(window));
  return FALSE;
}

// A window that is hidden does not say that the pointer has left it, and the
// button that closed it would be lit when it comes back.
void Hidden(GtkWidget* window) {
  GtkWidget* hears = gtk_widget_get_parent(Drawn(window));
  g_autoptr(GdkEvent) leave = gdk_event_new(GDK_LEAVE_NOTIFY);
  leave->crossing.mode = GDK_CROSSING_NORMAL;
  if (GdkWindow* its = gtk_widget_get_window(hears)) {
    leave->crossing.window = GDK_WINDOW(g_object_ref(its));
  }
  gboolean handled = FALSE;
  g_signal_emit_by_name(hears, "leave-notify-event", leave, &handled);
}

// Nor is it there again because the window is, as GTK would have it (at no
// time): it is once it moves.
gboolean Heard(GtkWidget*, GdkEvent* event) {
  return event->type == GDK_ENTER_NOTIFY &&
         event->crossing.time == GDK_CURRENT_TIME;
}

void Open(GtkApplication* app) {
  GtkWidget* window = gtk_application_window_new(app);
  gtk_window_set_title(GTK_WINDOW(window), "yamabiko");
  // No title bar over the panel: the bar across its top is one
  // (lib/windowbar.dart). GTK takes this for one, which nobody sees, and draws
  // around the window what a desktop would: a shadow, and edges to size it by.
  gtk_window_set_titlebar(GTK_WINDOW(window), gtk_fixed_new());
  GdkRectangle room{0, 0, 1280, 720};
  if (GdkMonitor* screen = gdk_display_get_monitor(gdk_display_get_default(), 0)) {
    gdk_monitor_get_workarea(screen, &room);
  }
  gtk_window_set_default_size(GTK_WINDOW(window), std::min(1280, room.width),
                              std::min(720, room.height));

  g_autoptr(FlDartProject) project = fl_dart_project_new();
  FlView* view = fl_view_new(project);
  gtk_widget_show(GTK_WIDGET(view));
  gtk_container_add(GTK_CONTAINER(window), GTK_WIDGET(view));
  g_signal_connect_swapped(view, "first-frame", G_CALLBACK(gtk_widget_show),
                           window);
  // Not with the view for what they are given: window_manager takes the first
  // that has it for the engine's, which ends the panel when the window closes.
  g_signal_connect(window, "map-event", G_CALLBACK(Mapped), nullptr);
  g_signal_connect(window, "hide", G_CALLBACK(Hidden), nullptr);
  g_signal_connect(gtk_widget_get_parent(Drawn(window)), "event",
                   G_CALLBACK(Heard), nullptr);
  gtk_widget_realize(GTK_WIDGET(view));
  fl_register_plugins(FL_PLUGIN_REGISTRY(view));
  notice_begin(fl_engine_get_binary_messenger(fl_view_get_engine(view)),
               GTK_WINDOW(window));
  gtk_widget_grab_focus(GTK_WIDGET(view));
}

void Activate(GtkApplication* app) {
  GList* windows = gtk_application_get_windows(app);
  if (windows == nullptr) {
    Open(app);
  } else {
    gtk_window_present(GTK_WINDOW(windows->data));
  }
}

}  // namespace

int main(int argc, char** argv) {
  // By this the desktop knows whose the window is: it is the name of the file
  // that has the panel among the applications (lib/desktop.dart).
  g_set_prgname(APPLICATION_ID);
  // One that is updated is started with --gapplication-replace.
  g_autoptr(GtkApplication) app =
      gtk_application_new(APPLICATION_ID, G_APPLICATION_ALLOW_REPLACEMENT);
  g_signal_connect(app, "activate", G_CALLBACK(Activate), nullptr);
  return g_application_run(G_APPLICATION(app), argc, argv);
}
