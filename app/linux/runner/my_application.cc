#include "my_application.h"

#include <flutter_linux/flutter_linux.h>
#ifdef GDK_WINDOWING_X11
#include <gdk/gdkx.h>

#include <cstring>
#endif

#include "flutter/generated_plugin_registrant.h"
#include "scale_watch.h"

struct _MyApplication {
  GtkApplication parent_instance;
  char** dart_entrypoint_arguments;
  FlMethodChannel* files;
  // "dev.selfhold.parley/links" (lib/data/link_inbox.dart): links the app
  // was opened with (tg://join?invite=..., https://t.me/...), kept until
  // the app takes them.
  FlMethodChannel* links;
  GPtrArray* pending_links;
  GtkWindow* window;
};

G_DEFINE_TYPE(MyApplication, my_application, GTK_TYPE_APPLICATION)

// Called when first Flutter frame received.
static void first_frame_cb(MyApplication* self, FlView* view) {
  gtk_widget_show(gtk_widget_get_toplevel(GTK_WIDGET(view)));
}

// "dev.selfhold.parley/files" "clipboard" (lib/data/local_files.dart): files
// copied in a file manager as {"uris": [...]}, or a picture as {"png":
// bytes}; nothing when the clipboard has only text, or text with a picture
// (spreadsheet cells), so that a paste stays a text paste. Read with the
// asynchronous requests: the call is answered from their callbacks.
static void clipboard_respond(gpointer call, FlValue* value) {
  fl_method_call_respond_success(FL_METHOD_CALL(call), value, nullptr);
  g_object_unref(call);
}

static void clipboard_empty(gpointer call) {
  g_autoptr(FlValue) out = fl_value_new_map();
  clipboard_respond(call, out);
}

static void clipboard_got_image(GtkClipboard* cb, GdkPixbuf* pixbuf,
                                gpointer call) {
  g_autoptr(FlValue) out = fl_value_new_map();
  gchar* buf = nullptr;
  gsize len = 0;
  if (pixbuf != nullptr &&
      gdk_pixbuf_save_to_buffer(pixbuf, &buf, &len, "png", nullptr, nullptr)) {
    fl_value_set_string_take(
        out, "png",
        fl_value_new_uint8_list(reinterpret_cast<const uint8_t*>(buf), len));
  }
  g_free(buf);
  clipboard_respond(call, out);
}

static void clipboard_got_png(GtkClipboard* cb, GtkSelectionData* d,
                              gpointer call) {
  gint len = 0;
  const guchar* data =
      d == nullptr ? nullptr : gtk_selection_data_get_data_with_length(d, &len);
  if (data == nullptr || len <= 0) {
    gtk_clipboard_request_image(cb, clipboard_got_image, call);
    return;
  }
  g_autoptr(FlValue) out = fl_value_new_map();
  fl_value_set_string_take(out, "png", fl_value_new_uint8_list(data, len));
  clipboard_respond(call, out);
}

static void clipboard_got_uris(GtkClipboard* cb, gchar** uris, gpointer call) {
  g_autoptr(FlValue) out = fl_value_new_map();
  if (uris != nullptr) {
    FlValue* list = fl_value_new_list();
    for (gchar** u = uris; *u != nullptr; u++) {
      fl_value_append_take(list, fl_value_new_string(*u));
    }
    fl_value_set_string_take(out, "uris", list);
  }
  clipboard_respond(call, out);
}

static void clipboard_got_targets(GtkClipboard* cb, GdkAtom* targets, gint n,
                                  gpointer call) {
  if (targets == nullptr || n <= 0) {
    clipboard_empty(call);
    return;
  }
  if (gtk_targets_include_uri(targets, n)) {
    gtk_clipboard_request_uris(cb, clipboard_got_uris, call);
    return;
  }
  if (!gtk_targets_include_image(targets, n, FALSE) ||
      gtk_targets_include_text(targets, n)) {
    clipboard_empty(call);
    return;
  }
  GdkAtom png = gdk_atom_intern_static_string("image/png");
  for (gint i = 0; i < n; i++) {
    if (targets[i] == png) {
      gtk_clipboard_request_contents(cb, png, clipboard_got_png, call);
      return;
    }
  }
  gtk_clipboard_request_image(cb, clipboard_got_image, call);
}

// "copyFile" {"path": ..., "image": bool}: puts a file on the clipboard
// as file managers copy files (text/uri-list, GNOME's
// x-special/gnome-copied-files) and a picture also as an image: pasted into
// a file manager it is the file, into a chat or an editor the picture.
enum { kCopyUris = 1, kCopyGnome = 2, kCopyImage = 3 };

static void copy_file_get(GtkClipboard* cb, GtkSelectionData* d, guint info,
                          gpointer data) {
  const gchar* path = static_cast<const gchar*>(data);
  g_autofree gchar* uri = g_filename_to_uri(path, nullptr, nullptr);
  if (uri == nullptr) return;
  switch (info) {
    case kCopyUris: {
      gchar* uris[] = {uri, nullptr};
      gtk_selection_data_set_uris(d, uris);
      break;
    }
    case kCopyGnome: {
      g_autofree gchar* s = g_strconcat("copy\n", uri, nullptr);
      gtk_selection_data_set(d, gtk_selection_data_get_target(d), 8,
                             reinterpret_cast<const guchar*>(s), strlen(s));
      break;
    }
    case kCopyImage: {
      g_autoptr(GdkPixbuf) pixbuf = gdk_pixbuf_new_from_file(path, nullptr);
      if (pixbuf != nullptr) gtk_selection_data_set_pixbuf(d, pixbuf);
      break;
    }
  }
}

static void copy_file_clear(GtkClipboard* cb, gpointer data) { g_free(data); }

static void copy_file(FlMethodCall* call) {
  FlValue* args = fl_method_call_get_args(call);
  FlValue* path = nullptr;
  FlValue* image = nullptr;
  if (args != nullptr && fl_value_get_type(args) == FL_VALUE_TYPE_MAP) {
    path = fl_value_lookup_string(args, "path");
    image = fl_value_lookup_string(args, "image");
  }
  if (path == nullptr || fl_value_get_type(path) != FL_VALUE_TYPE_STRING) {
    fl_method_call_respond_error(call, "files", "no path", nullptr, nullptr);
    return;
  }
  GtkTargetList* list = gtk_target_list_new(nullptr, 0);
  gtk_target_list_add_uri_targets(list, kCopyUris);
  gtk_target_list_add(list,
                      gdk_atom_intern_static_string("x-special/gnome-copied-files"),
                      0, kCopyGnome);
  if (image != nullptr && fl_value_get_type(image) == FL_VALUE_TYPE_BOOL &&
      fl_value_get_bool(image)) {
    gtk_target_list_add_image_targets(list, kCopyImage, TRUE);
  }
  gint n = 0;
  GtkTargetEntry* targets = gtk_target_table_new_from_list(list, &n);
  gtk_target_list_unref(list);
  gchar* owned = g_strdup(fl_value_get_string(path));
  gboolean ok = gtk_clipboard_set_with_data(
      gtk_clipboard_get(GDK_SELECTION_CLIPBOARD), targets, n, copy_file_get,
      copy_file_clear, owned);
  gtk_target_table_free(targets, n);
  if (!ok) g_free(owned);  // not taken: no clear call comes
  fl_method_call_respond_success(call, fl_value_new_bool(ok), nullptr);
}

static void files_call_cb(FlMethodChannel* channel, FlMethodCall* call,
                          gpointer user_data) {
  if (g_strcmp0(fl_method_call_get_name(call), "copyFile") == 0) {
    copy_file(call);
    return;
  }
  if (g_strcmp0(fl_method_call_get_name(call), "clipboard") != 0) {
    fl_method_call_respond_not_implemented(call, nullptr);
    return;
  }
  gtk_clipboard_request_targets(gtk_clipboard_get(GDK_SELECTION_CLIPBOARD),
                                clipboard_got_targets, g_object_ref(call));
}

// "take": the links that came since the last take, as a list of strings.
static void links_call_cb(FlMethodChannel* channel, FlMethodCall* call,
                          gpointer user_data) {
  MyApplication* self = MY_APPLICATION(user_data);
  if (g_strcmp0(fl_method_call_get_name(call), "take") != 0) {
    fl_method_call_respond_not_implemented(call, nullptr);
    return;
  }
  g_autoptr(FlValue) list = fl_value_new_list();
  for (guint i = 0; i < self->pending_links->len; i++) {
    fl_value_append_take(list, fl_value_new_string(static_cast<const gchar*>(
                                   g_ptr_array_index(self->pending_links, i))));
  }
  g_ptr_array_set_size(self->pending_links, 0);
  fl_method_call_respond_success(call, list, nullptr);
}

// Whether a command-line argument is a link to open (not a flag or a
// Dart entrypoint argument).
static gboolean is_link(const gchar* arg) {
  return g_str_has_prefix(arg, "tg:") || g_str_has_prefix(arg, "https://") ||
         g_str_has_prefix(arg, "http://");
}

// Keeps a link for the app and tells it, when it runs, to take it.
static void add_link(MyApplication* self, const gchar* uri) {
  g_ptr_array_add(self->pending_links, g_strdup(uri));
  if (self->links != nullptr) {
    fl_method_channel_invoke_method(self->links, "changed", nullptr, nullptr,
                                    nullptr, nullptr);
  }
}

// Implements GApplication::activate. A second activation (the app started
// again, a link opened) shows the window that is already there.
static void my_application_activate(GApplication* application) {
  MyApplication* self = MY_APPLICATION(application);
  if (self->window != nullptr) {
    gtk_window_present(self->window);
    return;
  }
  GtkWindow* window =
      GTK_WINDOW(gtk_application_window_new(GTK_APPLICATION(application)));
  self->window = window;
  g_object_add_weak_pointer(G_OBJECT(window),
                            reinterpret_cast<gpointer*>(&self->window));

  // No system title bar: the app draws its own (window_manager, see
  // lib/core/desktop/desktop_window.dart). The title stays for the taskbar.
  gtk_window_set_title(window, "Parley");
  gtk_window_set_decorated(window, FALSE);

  // Window icon (X11 taskbars). GNOME on Wayland takes the icon from the
  // .desktop entry the app writes on start (desktop_entry.dart).
  g_autofree gchar* exe = g_file_read_link("/proc/self/exe", nullptr);
  if (exe != nullptr) {
    g_autofree gchar* dir = g_path_get_dirname(exe);
    g_autofree gchar* icon = g_build_filename(
        dir, "data", "flutter_assets", "assets", "icon", "parley.png", nullptr);
    gtk_window_set_icon_from_file(window, icon, nullptr);
  }

  gtk_window_set_default_size(window, 1440, 900);

  g_autoptr(FlDartProject) project = fl_dart_project_new();
  fl_dart_project_set_dart_entrypoint_arguments(
      project, self->dart_entrypoint_arguments);

  FlView* view = fl_view_new(project);
  GdkRGBA background_color;
  // Background defaults to black, override it here if necessary, e.g. #00000000
  // for transparent.
  gdk_rgba_parse(&background_color, "#000000");
  fl_view_set_background_color(view, &background_color);
  gtk_widget_show(GTK_WIDGET(view));
  gtk_container_add(GTK_CONTAINER(window), GTK_WIDGET(view));
  scale_watch_attach(window);

  // Show the window when Flutter renders.
  // Requires the view to be realized so we can start rendering.
  g_signal_connect_swapped(view, "first-frame", G_CALLBACK(first_frame_cb),
                           self);
  gtk_widget_realize(GTK_WIDGET(view));

  fl_register_plugins(FL_PLUGIN_REGISTRY(view));

  g_autoptr(FlStandardMethodCodec) codec = fl_standard_method_codec_new();
  g_clear_object(&self->files);
  self->files = fl_method_channel_new(
      fl_engine_get_binary_messenger(fl_view_get_engine(view)),
      "dev.selfhold.parley/files", FL_METHOD_CODEC(codec));
  fl_method_channel_set_method_call_handler(self->files, files_call_cb, self,
                                            nullptr);
  g_clear_object(&self->links);
  self->links = fl_method_channel_new(
      fl_engine_get_binary_messenger(fl_view_get_engine(view)),
      "dev.selfhold.parley/links", FL_METHOD_CODEC(codec));
  fl_method_channel_set_method_call_handler(self->links, links_call_cb, self,
                                            nullptr);

  gtk_widget_grab_focus(GTK_WIDGET(view));
}

// Implements GApplication::open: links from the command line of this or
// (over D-Bus) a second launch, e.g. the desktop's tg:// handler.
static void my_application_open(GApplication* application, GFile** files,
                                gint n_files, const gchar* hint) {
  MyApplication* self = MY_APPLICATION(application);
  for (gint i = 0; i < n_files; i++) {
    g_autofree gchar* uri = g_file_get_uri(files[i]);
    if (uri != nullptr) add_link(self, uri);
  }
  my_application_activate(application);
}

// Implements GApplication::local_command_line. Links among the arguments
// are opened: here, or in the instance that already runs (release builds
// are unique per user; it gets them over D-Bus and this process exits).
static gboolean my_application_local_command_line(GApplication* application,
                                                  gchar*** arguments,
                                                  int* exit_status) {
  MyApplication* self = MY_APPLICATION(application);
  // Strip out the first argument as it is the binary name; links are not
  // the Dart entrypoint's.
  g_autoptr(GPtrArray) dart_args = g_ptr_array_new();
  g_autoptr(GPtrArray) files = g_ptr_array_new_with_free_func(g_object_unref);
  for (gchar** a = *arguments + 1; *a != nullptr; a++) {
    if (is_link(*a)) {
      g_ptr_array_add(files, g_file_new_for_uri(*a));
    } else {
      g_ptr_array_add(dart_args, g_strdup(*a));
    }
  }
  g_ptr_array_add(dart_args, nullptr);
  self->dart_entrypoint_arguments = reinterpret_cast<gchar**>(
      g_ptr_array_free(g_steal_pointer(&dart_args), FALSE));

  g_autoptr(GError) error = nullptr;
  if (!g_application_register(application, nullptr, &error)) {
    g_warning("Failed to register: %s", error->message);
    *exit_status = 1;
    return TRUE;
  }

  if (files->len > 0) {
    g_application_open(application, reinterpret_cast<GFile**>(files->pdata),
                       static_cast<gint>(files->len), "");
  } else {
    g_application_activate(application);
  }
  *exit_status = 0;

  return TRUE;
}

// Implements GApplication::startup.
static void my_application_startup(GApplication* application) {
  // MyApplication* self = MY_APPLICATION(object);

  // Perform any actions required at application startup.

  G_APPLICATION_CLASS(my_application_parent_class)->startup(application);
}

// Implements GApplication::shutdown.
static void my_application_shutdown(GApplication* application) {
  // MyApplication* self = MY_APPLICATION(object);

  // Perform any actions required at application shutdown.

  G_APPLICATION_CLASS(my_application_parent_class)->shutdown(application);
}

// Implements GObject::dispose.
static void my_application_dispose(GObject* object) {
  MyApplication* self = MY_APPLICATION(object);
  g_clear_pointer(&self->dart_entrypoint_arguments, g_strfreev);
  g_clear_object(&self->files);
  g_clear_object(&self->links);
  g_clear_pointer(&self->pending_links, g_ptr_array_unref);
  G_OBJECT_CLASS(my_application_parent_class)->dispose(object);
}

static void my_application_class_init(MyApplicationClass* klass) {
  G_APPLICATION_CLASS(klass)->activate = my_application_activate;
  G_APPLICATION_CLASS(klass)->open = my_application_open;
  G_APPLICATION_CLASS(klass)->local_command_line =
      my_application_local_command_line;
  G_APPLICATION_CLASS(klass)->startup = my_application_startup;
  G_APPLICATION_CLASS(klass)->shutdown = my_application_shutdown;
  G_OBJECT_CLASS(klass)->dispose = my_application_dispose;
}

static void my_application_init(MyApplication* self) {
  self->pending_links = g_ptr_array_new_with_free_func(g_free);
}

MyApplication* my_application_new() {
  // Set the program name to the application ID, which helps various systems
  // like GTK and desktop environments map this running application to its
  // corresponding .desktop file. This ensures better integration by allowing
  // the application to be recognized beyond its binary name.
  g_set_prgname(APPLICATION_ID);

  // Release builds run once per user: starting the app again (or opening a
  // tg:// link) shows the running window. Debug builds stay non-unique so
  // that a development run does not hand over to an installed Parley.
#ifdef NDEBUG
  GApplicationFlags flags = G_APPLICATION_HANDLES_OPEN;
#else
  GApplicationFlags flags = static_cast<GApplicationFlags>(
      G_APPLICATION_HANDLES_OPEN | G_APPLICATION_NON_UNIQUE);
#endif
  return MY_APPLICATION(g_object_new(my_application_get_type(),
                                     "application-id", APPLICATION_ID, "flags",
                                     flags, nullptr));
}
