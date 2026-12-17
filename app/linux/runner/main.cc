#include <gtk/gtk.h>

#include <cstdlib>

#include "my_application.h"

int main(int argc, char** argv) {
  // Prefer Wayland: on XWayland, mutter at times stops answering GTK's
  // frame sync ("Frame has assigned frame counter but no frame drawn time"),
  // and the window stops showing new frames for good. X11 stays the
  // fallback; an explicit GDK_BACKEND (GDK_BACKEND=x11) still wins.
  if (getenv("GDK_BACKEND") == nullptr) {
    gdk_set_allowed_backends("wayland,x11");
  }
  g_autoptr(MyApplication) app = my_application_new();
  return g_application_run(G_APPLICATION(app), argc, argv);
}
