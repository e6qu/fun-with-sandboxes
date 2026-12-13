// java.util.prefs as the Linux JDK keeps it: in files below the user's home
// (and /etc/.java for the system tree), not in macOS's preferences daemon,
// which a container cannot reach and which would keep them on the host. The
// image links this module into the JDK, where java.prefs's lookup of a
// PreferencesFactory finds it ahead of the platform's own.
module fws.prefs {
    requires java.prefs;
    provides java.util.prefs.PreferencesFactory with fws.prefs.FilePreferencesFactory;
}
