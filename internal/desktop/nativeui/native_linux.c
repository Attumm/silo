//go:build linux && cgo

#define _GNU_SOURCE
#include <dlfcn.h>
#include <pthread.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

extern void goSiloLinuxWillTerminate(void);
extern void goSiloLinuxTrayAction(int action);
extern void goSiloLinuxOpenExternal(const char *cURI);

typedef int gboolean;
typedef unsigned int guint;
typedef unsigned long gulong;
typedef size_t gsize;
typedef void *gpointer;

typedef struct {
	int min_width;
	int min_height;
	int max_width;
	int max_height;
	int base_width;
	int base_height;
	int width_inc;
	int height_inc;
	double min_aspect;
	double max_aspect;
	int win_gravity;
} siloGdkGeometry;

// Dynamically resolved GLib / GObject / GdkPixbuf / GTK3 / WebKit2GTK / AppIndicator symbols
static int (*p_gtk_init_check)(int *, char ***) = NULL;
static void (*p_gtk_main)(void) = NULL;
static void (*p_gtk_main_quit)(void) = NULL;
static void *(*p_gtk_window_new)(int) = NULL;
static void (*p_gtk_window_set_title)(void *, const char *) = NULL;
static void (*p_gtk_window_set_default_size)(void *, int, int) = NULL;
static void (*p_gtk_window_set_geometry_hints)(void *, void *, const siloGdkGeometry *, int) = NULL;
static void (*p_gtk_window_set_icon)(void *, void *) = NULL;
static void (*p_gtk_window_set_icon_name)(void *, const char *) = NULL;
static void (*p_gtk_window_present)(void *) = NULL;
static void (*p_gtk_container_add)(void *, void *) = NULL;
static void (*p_gtk_widget_show_all)(void *) = NULL;
static void (*p_gtk_widget_show)(void *) = NULL;
static void (*p_gtk_widget_hide)(void *) = NULL;
static void (*p_gtk_widget_destroy)(void *) = NULL;
static void (*p_gtk_widget_set_sensitive)(void *, gboolean) = NULL;
static void *(*p_gtk_message_dialog_new)(void *, int, int, int, const char *, ...) = NULL;
static int (*p_gtk_dialog_run)(void *) = NULL;

static void *(*p_gtk_menu_new)(void) = NULL;
static void *(*p_gtk_menu_item_new_with_label)(const char *) = NULL;
static void (*p_gtk_menu_item_set_label)(void *, const char *) = NULL;
static void *(*p_gtk_separator_menu_item_new)(void) = NULL;
static void (*p_gtk_menu_shell_append)(void *, void *) = NULL;
static void (*p_gtk_menu_popup_at_pointer)(void *, const void *) = NULL;

static void *(*p_gtk_status_icon_new_from_pixbuf)(void *) = NULL;
static void *(*p_gtk_status_icon_new_from_icon_name)(const char *) = NULL;
static void (*p_gtk_status_icon_set_tooltip_text)(void *, const char *) = NULL;
static void (*p_gtk_status_icon_set_visible)(void *, gboolean) = NULL;

static void *(*p_gdk_pixbuf_loader_new)(void) = NULL;
static gboolean (*p_gdk_pixbuf_loader_write)(void *, const unsigned char *, gsize, void **) = NULL;
static gboolean (*p_gdk_pixbuf_loader_close)(void *, void **) = NULL;
static void *(*p_gdk_pixbuf_loader_get_pixbuf)(void *) = NULL;

static void *(*p_gtk_file_chooser_native_new)(const char *, void *, int, const char *, const char *) = NULL;
static int (*p_gtk_native_dialog_run)(void *) = NULL;
static void (*p_gtk_native_dialog_destroy)(void *) = NULL;
static gboolean (*p_gtk_file_chooser_set_current_folder)(void *, const char *) = NULL;
static char *(*p_gtk_file_chooser_get_filename)(void *) = NULL;

static gulong (*p_g_signal_connect_data)(void *, const char *, void *, gpointer, void *, int) = NULL;
static guint (*p_g_idle_add)(gboolean (*)(gpointer), gpointer) = NULL;
static void (*p_g_free)(void *) = NULL;
static void (*p_g_object_unref)(void *) = NULL;
static void *(*p_g_object_ref)(void *) = NULL;

static void *(*p_webkit_web_view_new)(void) = NULL;
static void (*p_webkit_web_view_load_uri)(void *, const char *) = NULL;
static void *(*p_webkit_navigation_policy_decision_get_navigation_action)(void *) = NULL;
static void *(*p_webkit_navigation_action_get_request)(void *) = NULL;
static const char *(*p_webkit_uri_request_get_uri)(void *) = NULL;
static void (*p_webkit_policy_decision_ignore)(void *) = NULL;

static void *(*p_app_indicator_new)(const char *, const char *, int) = NULL;
static void (*p_app_indicator_set_status)(void *, int) = NULL;
static void (*p_app_indicator_set_menu)(void *, void *) = NULL;

static void *gLinuxWindow = NULL;
static void *gLinuxWebView = NULL;
static void *gLinuxTrayMenu = NULL;
static void *gLinuxStatusItem = NULL;
static void *gLinuxFolderItem = NULL;
static void *gLinuxPowerItem = NULL;
static void *gLinuxStatusIcon = NULL;
static int gLinuxReady = 0;

static unsigned char *gIcon64Bytes = NULL;
static int gIcon64Len = 0;
static unsigned char *gTray22Bytes = NULL;
static int gTray22Len = 0;

void siloLinuxSetIcons(const void *icon64, int icon64Len, const void *tray22, int tray22Len) {
	if (gIcon64Bytes) { free(gIcon64Bytes); gIcon64Bytes = NULL; gIcon64Len = 0; }
	if (gTray22Bytes) { free(gTray22Bytes); gTray22Bytes = NULL; gTray22Len = 0; }
	if (icon64 != NULL && icon64Len > 0) {
		gIcon64Bytes = (unsigned char *)malloc((size_t)icon64Len);
		if (gIcon64Bytes) {
			memcpy(gIcon64Bytes, icon64, (size_t)icon64Len);
			gIcon64Len = icon64Len;
		}
	}
	if (tray22 != NULL && tray22Len > 0) {
		gTray22Bytes = (unsigned char *)malloc((size_t)tray22Len);
		if (gTray22Bytes) {
			memcpy(gTray22Bytes, tray22, (size_t)tray22Len);
			gTray22Len = tray22Len;
		}
	}
}

static void *decodePixbufFromPNG(const unsigned char *buf, int len) {
	if (!buf || len <= 0 || !p_gdk_pixbuf_loader_new || !p_gdk_pixbuf_loader_write || !p_gdk_pixbuf_loader_close || !p_gdk_pixbuf_loader_get_pixbuf) {
		return NULL;
	}
	void *loader = p_gdk_pixbuf_loader_new();
	if (!loader) return NULL;
	void *pix = NULL;
	if (p_gdk_pixbuf_loader_write(loader, buf, (gsize)len, NULL) && p_gdk_pixbuf_loader_close(loader, NULL)) {
		pix = p_gdk_pixbuf_loader_get_pixbuf(loader);
		if (pix && p_g_object_ref) {
			p_g_object_ref(pix);
		}
	} else {
		p_gdk_pixbuf_loader_close(loader, NULL);
	}
	if (p_g_object_unref) {
		p_g_object_unref(loader);
	}
	return pix;
}

static pthread_mutex_t gStateMu = PTHREAD_MUTEX_INITIALIZER;
static int gCachedRun = 1;
static int gCachedPort = 8000;
static char gCachedFolder[256] = "Downloads";

static gboolean refreshTrayLabelsIdle(gpointer unused) {
	(void)unused;
	pthread_mutex_lock(&gStateMu);
	int running = gCachedRun;
	int port = gCachedPort;
	char folder[256];
	snprintf(folder, sizeof(folder), "%s", gCachedFolder);
	pthread_mutex_unlock(&gStateMu);

	char statusBuf[320];
	if (running) {
		snprintf(statusBuf, sizeof(statusBuf), "● Silo Running · Port %d", port);
	} else {
		snprintf(statusBuf, sizeof(statusBuf), "○ Silo Stopped · Port %d", port);
	}
	char folderBuf[320];
	snprintf(folderBuf, sizeof(folderBuf), "Folder: %s", folder);

	if (gLinuxStatusItem && p_gtk_menu_item_set_label) {
		p_gtk_menu_item_set_label(gLinuxStatusItem, statusBuf);
	}
	if (gLinuxFolderItem && p_gtk_menu_item_set_label) {
		p_gtk_menu_item_set_label(gLinuxFolderItem, folderBuf);
	}
	if (gLinuxPowerItem && p_gtk_menu_item_set_label) {
		p_gtk_menu_item_set_label(gLinuxPowerItem, running ? "Stop Server" : "Start Server");
	}
	if (gLinuxStatusIcon && p_gtk_status_icon_set_tooltip_text) {
		p_gtk_status_icon_set_tooltip_text(gLinuxStatusIcon, statusBuf);
	}
	return 0;
}

static gboolean onWindowDeleteHideToTray(void *widget, void *event, gpointer data) {
	(void)event;
	(void)data;
	if (p_gtk_widget_hide) {
		p_gtk_widget_hide(widget);
	}
	return 1; // TRUE -> prevent destroy, keep running in tray
}

static gboolean onWebViewDecidePolicy(void *webView, void *decision, int decisionType, gpointer data) {
	(void)webView;
	(void)data;
	// WEBKIT_POLICY_DECISION_TYPE_NEW_WINDOW_ACTION == 1 (e.g. target="_blank" / window.open)
	if (decisionType == 1 &&
	    p_webkit_navigation_policy_decision_get_navigation_action &&
	    p_webkit_navigation_action_get_request &&
	    p_webkit_uri_request_get_uri &&
	    p_webkit_policy_decision_ignore) {
		void *navAct = p_webkit_navigation_policy_decision_get_navigation_action(decision);
		if (navAct) {
			void *req = p_webkit_navigation_action_get_request(navAct);
			if (req) {
				const char *uri = p_webkit_uri_request_get_uri(req);
				if (uri && uri[0] != '\0') {
					goSiloLinuxOpenExternal(uri);
				}
			}
		}
		p_webkit_policy_decision_ignore(decision);
		return 1;
	}
	return 0;
}

static void onMenuOpenWindow(void *item, gpointer data) {
	(void)item;
	(void)data;
	if (gLinuxWindow && p_gtk_widget_show && p_gtk_window_present) {
		p_gtk_widget_show(gLinuxWindow);
		p_gtk_window_present(gLinuxWindow);
	}
}

static void onMenuTrayAction(void *item, gpointer data) {
	(void)item;
	int act = (int)(intptr_t)data;
	goSiloLinuxTrayAction(act);
}

static void onMenuQuit(void *item, gpointer data) {
	(void)item;
	(void)data;
	goSiloLinuxWillTerminate();
	if (p_gtk_main_quit) {
		p_gtk_main_quit();
	}
}

static void onStatusIconActivate(void *icon, gpointer data) {
	(void)icon;
	(void)data;
	onMenuOpenWindow(NULL, NULL);
}

static void onStatusIconPopup(void *icon, guint button, guint activateTime, gpointer data) {
	(void)icon;
	(void)button;
	(void)activateTime;
	(void)data;
	if (gLinuxTrayMenu && p_gtk_menu_popup_at_pointer) {
		p_gtk_menu_popup_at_pointer(gLinuxTrayMenu, NULL);
	}
}

static gboolean focusWindowIdle(gpointer unused) {
	(void)unused;
	onMenuOpenWindow(NULL, NULL);
	return 0;
}

static gboolean quitAppIdle(gpointer unused) {
	(void)unused;
	if (gLinuxReady && p_gtk_main_quit) {
		p_gtk_main_quit();
	}
	return 0;
}

typedef struct {
	const char *initialDir;
	char *chosen;
	int cancelled;
	int done;
	pthread_mutex_t mu;
	pthread_cond_t cv;
} folderDialogSync;

static gboolean pickFolderIdle(gpointer arg) {
	folderDialogSync *req = (folderDialogSync *)arg;
	// GTK_FILE_CHOOSER_ACTION_SELECT_FOLDER = 2, GTK_RESPONSE_ACCEPT = -3
	void *dlg = p_gtk_file_chooser_native_new(
		"Choose Folder to Share with Silo",
		gLinuxWindow,
		2,
		"Share Folder",
		"Cancel"
	);
	if (dlg != NULL) {
		if (req->initialDir && req->initialDir[0] != '\0' && p_gtk_file_chooser_set_current_folder) {
			p_gtk_file_chooser_set_current_folder(dlg, req->initialDir);
		}
		int resp = p_gtk_native_dialog_run(dlg);
		if (resp == -3 && p_gtk_file_chooser_get_filename) {
			char *gpath = p_gtk_file_chooser_get_filename(dlg);
			if (gpath != NULL) {
				req->chosen = strdup(gpath);
				req->cancelled = 0;
				if (p_g_free) p_g_free(gpath);
			}
		}
		if (p_gtk_native_dialog_destroy) p_gtk_native_dialog_destroy(dlg);
		if (p_g_object_unref) p_g_object_unref(dlg);
	}

	pthread_mutex_lock(&req->mu);
	req->done = 1;
	pthread_cond_signal(&req->cv);
	pthread_mutex_unlock(&req->mu);
	return 0;
}

#define LOAD_SYM(handle, var, name) do { \
	*(void **)(&(var)) = dlsym((handle), (name)); \
	if ((var) == NULL) { \
		snprintf(errBuf, errBufLen, "missing symbol %s", (name)); \
		return -1; \
	} \
} while (0)

int siloLinuxRunApp(const char *cURL, char *errBuf, int errBufLen) {
	void *gtkLib = dlopen("libgtk-3.so.0", RTLD_LAZY | RTLD_GLOBAL);
	if (!gtkLib) {
		snprintf(errBuf, errBufLen, "GTK3 runtime (libgtk-3.so.0) is not installed");
		return -1;
	}

	LOAD_SYM(gtkLib, p_gtk_init_check, "gtk_init_check");
	*(void **)(&p_gtk_window_set_title) = dlsym(gtkLib, "gtk_window_set_title");
	*(void **)(&p_gtk_message_dialog_new) = dlsym(gtkLib, "gtk_message_dialog_new");
	*(void **)(&p_gtk_dialog_run) = dlsym(gtkLib, "gtk_dialog_run");
	*(void **)(&p_gtk_widget_destroy) = dlsym(gtkLib, "gtk_widget_destroy");

	int argc = 0;
	if (!p_gtk_init_check(&argc, NULL)) {
		snprintf(errBuf, errBufLen, "gtk_init_check failed (no active X11/Wayland display)");
		return -1;
	}

	void *wkLib = dlopen("libwebkit2gtk-4.1.so.0", RTLD_LAZY | RTLD_GLOBAL);
	if (!wkLib) {
		wkLib = dlopen("libwebkit2gtk-4.0.so.37", RTLD_LAZY | RTLD_GLOBAL);
	}
	if (!wkLib) {
		if (p_gtk_message_dialog_new && p_gtk_dialog_run) {
			void *dlg = p_gtk_message_dialog_new(
				NULL, 0, 3, 1,
				"%s",
				"Silo requires WebKit2GTK to display its desktop window.\n\nPlease install libwebkit2gtk-4.1-0 (or install Silo via the .deb package)."
			);
			if (dlg) {
				if (p_gtk_window_set_title) p_gtk_window_set_title(dlg, "Silo — WebKit2GTK Required");
				p_gtk_dialog_run(dlg);
				if (p_gtk_widget_destroy) p_gtk_widget_destroy(dlg);
			}
		}
		snprintf(errBuf, errBufLen, "WebKit2GTK runtime (libwebkit2gtk-4.1-0 or libwebkit2gtk-4.0-37) is not installed");
		return -1;
	}

	LOAD_SYM(gtkLib, p_gtk_main, "gtk_main");
	LOAD_SYM(gtkLib, p_gtk_main_quit, "gtk_main_quit");
	LOAD_SYM(gtkLib, p_gtk_window_new, "gtk_window_new");
	LOAD_SYM(gtkLib, p_gtk_window_set_title, "gtk_window_set_title");
	LOAD_SYM(gtkLib, p_gtk_window_set_default_size, "gtk_window_set_default_size");
	*(void **)(&p_gtk_window_set_geometry_hints) = dlsym(gtkLib, "gtk_window_set_geometry_hints");
	*(void **)(&p_gtk_window_set_icon) = dlsym(gtkLib, "gtk_window_set_icon");
	*(void **)(&p_gtk_window_set_icon_name) = dlsym(gtkLib, "gtk_window_set_icon_name");
	LOAD_SYM(gtkLib, p_gtk_window_present, "gtk_window_present");
	LOAD_SYM(gtkLib, p_gtk_container_add, "gtk_container_add");
	LOAD_SYM(gtkLib, p_gtk_widget_show_all, "gtk_widget_show_all");
	LOAD_SYM(gtkLib, p_gtk_widget_show, "gtk_widget_show");
	LOAD_SYM(gtkLib, p_gtk_widget_hide, "gtk_widget_hide");
	LOAD_SYM(gtkLib, p_gtk_widget_set_sensitive, "gtk_widget_set_sensitive");

	LOAD_SYM(gtkLib, p_gtk_menu_new, "gtk_menu_new");
	LOAD_SYM(gtkLib, p_gtk_menu_item_new_with_label, "gtk_menu_item_new_with_label");
	LOAD_SYM(gtkLib, p_gtk_menu_item_set_label, "gtk_menu_item_set_label");
	LOAD_SYM(gtkLib, p_gtk_separator_menu_item_new, "gtk_separator_menu_item_new");
	LOAD_SYM(gtkLib, p_gtk_menu_shell_append, "gtk_menu_shell_append");
	*(void **)(&p_gtk_menu_popup_at_pointer) = dlsym(gtkLib, "gtk_menu_popup_at_pointer");

	*(void **)(&p_gtk_status_icon_new_from_pixbuf) = dlsym(gtkLib, "gtk_status_icon_new_from_pixbuf");
	*(void **)(&p_gtk_status_icon_new_from_icon_name) = dlsym(gtkLib, "gtk_status_icon_new_from_icon_name");
	*(void **)(&p_gtk_status_icon_set_tooltip_text) = dlsym(gtkLib, "gtk_status_icon_set_tooltip_text");
	*(void **)(&p_gtk_status_icon_set_visible) = dlsym(gtkLib, "gtk_status_icon_set_visible");

	*(void **)(&p_gdk_pixbuf_loader_new) = dlsym(gtkLib, "gdk_pixbuf_loader_new");
	*(void **)(&p_gdk_pixbuf_loader_write) = dlsym(gtkLib, "gdk_pixbuf_loader_write");
	*(void **)(&p_gdk_pixbuf_loader_close) = dlsym(gtkLib, "gdk_pixbuf_loader_close");
	*(void **)(&p_gdk_pixbuf_loader_get_pixbuf) = dlsym(gtkLib, "gdk_pixbuf_loader_get_pixbuf");

	*(void **)(&p_gtk_file_chooser_native_new) = dlsym(gtkLib, "gtk_file_chooser_native_new");
	*(void **)(&p_gtk_native_dialog_run) = dlsym(gtkLib, "gtk_native_dialog_run");
	*(void **)(&p_gtk_native_dialog_destroy) = dlsym(gtkLib, "gtk_native_dialog_destroy");
	*(void **)(&p_gtk_file_chooser_set_current_folder) = dlsym(gtkLib, "gtk_file_chooser_set_current_folder");
	*(void **)(&p_gtk_file_chooser_get_filename) = dlsym(gtkLib, "gtk_file_chooser_get_filename");

	LOAD_SYM(gtkLib, p_g_signal_connect_data, "g_signal_connect_data");
	LOAD_SYM(gtkLib, p_g_idle_add, "g_idle_add");
	LOAD_SYM(gtkLib, p_g_free, "g_free");
	LOAD_SYM(gtkLib, p_g_object_unref, "g_object_unref");
	*(void **)(&p_g_object_ref) = dlsym(gtkLib, "g_object_ref");

	LOAD_SYM(wkLib, p_webkit_web_view_new, "webkit_web_view_new");
	LOAD_SYM(wkLib, p_webkit_web_view_load_uri, "webkit_web_view_load_uri");
	*(void **)(&p_webkit_navigation_policy_decision_get_navigation_action) = dlsym(wkLib, "webkit_navigation_policy_decision_get_navigation_action");
	*(void **)(&p_webkit_navigation_action_get_request) = dlsym(wkLib, "webkit_navigation_action_get_request");
	*(void **)(&p_webkit_uri_request_get_uri) = dlsym(wkLib, "webkit_uri_request_get_uri");
	*(void **)(&p_webkit_policy_decision_ignore) = dlsym(wkLib, "webkit_policy_decision_ignore");

	void *appPixbuf = decodePixbufFromPNG(gIcon64Bytes, gIcon64Len);
	void *trayPixbuf = decodePixbufFromPNG(gTray22Bytes, gTray22Len);

	// Build System Tray Menu
	gLinuxTrayMenu = p_gtk_menu_new();
	gLinuxStatusItem = p_gtk_menu_item_new_with_label("● Silo Running");
	p_gtk_widget_set_sensitive(gLinuxStatusItem, 0);
	p_gtk_menu_shell_append(gLinuxTrayMenu, gLinuxStatusItem);

	gLinuxFolderItem = p_gtk_menu_item_new_with_label("Folder: Downloads");
	p_gtk_widget_set_sensitive(gLinuxFolderItem, 0);
	p_gtk_menu_shell_append(gLinuxTrayMenu, gLinuxFolderItem);

	p_gtk_menu_shell_append(gLinuxTrayMenu, p_gtk_separator_menu_item_new());

	void *openItem = p_gtk_menu_item_new_with_label("Open Silo Window");
	p_g_signal_connect_data(openItem, "activate", (void *)onMenuOpenWindow, NULL, NULL, 0);
	p_gtk_menu_shell_append(gLinuxTrayMenu, openItem);

	void *folderItem = p_gtk_menu_item_new_with_label("Choose Folder…");
	p_g_signal_connect_data(folderItem, "activate", (void *)onMenuTrayAction, (gpointer)(intptr_t)2, NULL, 0);
	p_gtk_menu_shell_append(gLinuxTrayMenu, folderItem);

	gLinuxPowerItem = p_gtk_menu_item_new_with_label("Stop Server");
	p_g_signal_connect_data(gLinuxPowerItem, "activate", (void *)onMenuTrayAction, (gpointer)(intptr_t)1, NULL, 0);
	p_gtk_menu_shell_append(gLinuxTrayMenu, gLinuxPowerItem);

	void *mountItem = p_gtk_menu_item_new_with_label("Mount Network Drive (WebDAV)");
	p_g_signal_connect_data(mountItem, "activate", (void *)onMenuTrayAction, (gpointer)(intptr_t)3, NULL, 0);
	p_gtk_menu_shell_append(gLinuxTrayMenu, mountItem);

	void *browserItem = p_gtk_menu_item_new_with_label("Open Web UI in Browser");
	p_g_signal_connect_data(browserItem, "activate", (void *)onMenuTrayAction, (gpointer)(intptr_t)4, NULL, 0);
	p_gtk_menu_shell_append(gLinuxTrayMenu, browserItem);

	p_gtk_menu_shell_append(gLinuxTrayMenu, p_gtk_separator_menu_item_new());

	void *quitItem = p_gtk_menu_item_new_with_label("Quit Silo");
	p_g_signal_connect_data(quitItem, "activate", (void *)onMenuQuit, NULL, NULL, 0);
	p_gtk_menu_shell_append(gLinuxTrayMenu, quitItem);
	p_gtk_widget_show_all(gLinuxTrayMenu);

	// Prefer Ayatana / Ubuntu AppIndicator for modern GNOME/KDE/XFCE trays, fallback to GtkStatusIcon with embedded pixbuf
	void *indLib = dlopen("libayatana-appindicator3.so.1", RTLD_LAZY);
	if (!indLib) indLib = dlopen("libappindicator3.so.1", RTLD_LAZY);
	if (indLib) {
		*(void **)(&p_app_indicator_new) = dlsym(indLib, "app_indicator_new");
		*(void **)(&p_app_indicator_set_status) = dlsym(indLib, "app_indicator_set_status");
		*(void **)(&p_app_indicator_set_menu) = dlsym(indLib, "app_indicator_set_menu");
	}
	if (p_app_indicator_new && p_app_indicator_set_status && p_app_indicator_set_menu) {
		void *ind = p_app_indicator_new("silo-desktop", "silo-desktop", 0);
		if (ind) {
			p_app_indicator_set_status(ind, 1); // APP_INDICATOR_STATUS_ACTIVE
			p_app_indicator_set_menu(ind, gLinuxTrayMenu);
		}
	} else {
		if (trayPixbuf && p_gtk_status_icon_new_from_pixbuf) {
			gLinuxStatusIcon = p_gtk_status_icon_new_from_pixbuf(trayPixbuf);
		} else if (p_gtk_status_icon_new_from_icon_name) {
			gLinuxStatusIcon = p_gtk_status_icon_new_from_icon_name("silo-desktop");
		}
		if (gLinuxStatusIcon) {
			if (p_gtk_status_icon_set_visible) p_gtk_status_icon_set_visible(gLinuxStatusIcon, 1);
			p_g_signal_connect_data(gLinuxStatusIcon, "activate", (void *)onStatusIconActivate, NULL, NULL, 0);
			p_g_signal_connect_data(gLinuxStatusIcon, "popup-menu", (void *)onStatusIconPopup, NULL, NULL, 0);
		}
	}
	refreshTrayLabelsIdle(NULL);

	// Create Native GTK3 Window + WebKit2GTK WebView (default 1280x960, min 1024x760)
	gLinuxWindow = p_gtk_window_new(0); // GTK_WINDOW_TOPLEVEL
	p_gtk_window_set_title(gLinuxWindow, "Silo");
	p_gtk_window_set_default_size(gLinuxWindow, 1280, 960);
	if (p_gtk_window_set_geometry_hints) {
		siloGdkGeometry geom;
		memset(&geom, 0, sizeof(geom));
		geom.min_width = 1024;
		geom.min_height = 760;
		p_gtk_window_set_geometry_hints(gLinuxWindow, NULL, &geom, 1 << 1); // GDK_HINT_MIN_SIZE
	}
	if (p_gtk_window_set_icon_name) {
		p_gtk_window_set_icon_name(gLinuxWindow, "silo-desktop");
	}
	if (appPixbuf && p_gtk_window_set_icon) {
		p_gtk_window_set_icon(gLinuxWindow, appPixbuf);
	}
	if (appPixbuf && p_g_object_unref) {
		p_g_object_unref(appPixbuf);
	}
	if (trayPixbuf && p_g_object_unref) {
		p_g_object_unref(trayPixbuf);
	}

	p_g_signal_connect_data(gLinuxWindow, "delete-event", (void *)onWindowDeleteHideToTray, NULL, NULL, 0);

	gLinuxWebView = p_webkit_web_view_new();
	p_g_signal_connect_data(gLinuxWebView, "decide-policy", (void *)onWebViewDecidePolicy, NULL, NULL, 0);
	p_gtk_container_add(gLinuxWindow, gLinuxWebView);
	p_webkit_web_view_load_uri(gLinuxWebView, cURL);
	p_gtk_widget_show_all(gLinuxWindow);

	gLinuxReady = 1;
	p_gtk_main();
	gLinuxReady = 0;
	return 0;
}

void siloLinuxQuitApp(void) {
	if (gLinuxReady && p_g_idle_add) {
		p_g_idle_add(quitAppIdle, NULL);
	}
}

void siloLinuxFocusWindow(void) {
	if (gLinuxReady && p_g_idle_add) {
		p_g_idle_add(focusWindowIdle, NULL);
	}
}

void siloLinuxUpdateTray(int running, int port, const char *cFolder) {
	pthread_mutex_lock(&gStateMu);
	gCachedRun = running;
	gCachedPort = port;
	if (cFolder) {
		snprintf(gCachedFolder, sizeof(gCachedFolder), "%s", cFolder);
	}
	pthread_mutex_unlock(&gStateMu);

	if (gLinuxReady && p_g_idle_add) {
		p_g_idle_add(refreshTrayLabelsIdle, NULL);
	}
}

char *siloLinuxPickFolder(const char *cInitialDir, int *outCancelled, int *outSupported) {
	if (!gLinuxReady || !p_g_idle_add || !p_gtk_file_chooser_native_new || !p_gtk_native_dialog_run) {
		*outSupported = 0;
		*outCancelled = 1;
		return NULL;
	}
	*outSupported = 1;
	folderDialogSync req;
	req.initialDir = cInitialDir;
	req.chosen = NULL;
	req.cancelled = 1;
	req.done = 0;
	pthread_mutex_init(&req.mu, NULL);
	pthread_cond_init(&req.cv, NULL);

	p_g_idle_add(pickFolderIdle, &req);

	pthread_mutex_lock(&req.mu);
	while (!req.done) {
		pthread_cond_wait(&req.cv, &req.mu);
	}
	pthread_mutex_unlock(&req.mu);

	pthread_mutex_destroy(&req.mu);
	pthread_cond_destroy(&req.cv);

	*outCancelled = req.cancelled;
	return req.chosen;
}
