package fws.prefs;

import java.util.prefs.Preferences;
import java.util.prefs.PreferencesFactory;

/**
 * The user and system preference trees, each kept in one file: the user's
 * at {@code ~/.java/.userPrefs} and the system's at {@code /etc/.java/.systemPrefs},
 * or below the directories the {@code java.util.prefs.userRoot} and
 * {@code java.util.prefs.systemRoot} properties name, as on Linux.
 */
public final class FilePreferencesFactory implements PreferencesFactory {
    @Override
    public Preferences userRoot() {
        return FilePreferences.userTree();
    }

    @Override
    public Preferences systemRoot() {
        return FilePreferences.systemTree();
    }
}
