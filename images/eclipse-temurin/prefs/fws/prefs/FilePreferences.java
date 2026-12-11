package fws.prefs;

import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.nio.channels.FileChannel;
import java.nio.file.Files;
import java.nio.file.NoSuchFileException;
import java.nio.file.Path;
import java.nio.file.StandardCopyOption;
import java.nio.file.StandardOpenOption;
import java.nio.file.attribute.PosixFilePermission;
import java.nio.file.attribute.PosixFilePermissions;
import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.Objects;
import java.util.Properties;
import java.util.Set;
import java.util.TreeMap;
import java.util.function.Predicate;
import java.util.prefs.AbstractPreferences;
import java.util.prefs.BackingStoreException;
import java.util.prefs.Preferences;

/**
 * A node of a preference tree kept in one properties file. The file holds
 * {@code N<path>} for each node but the root, and {@code K<length of path>:<path><key>}
 * for each of a node's keys, the length telling the path from a key that
 * holds a slash. A node keeps what it read and the changes made to it since,
 * and a sync or flush applies those changes to what the file holds then,
 * under a lock on the file that other JVMs take as well, so that each JVM's
 * changes reach the file and none overwrites another's. Changes not flushed
 * are flushed as the JVM exits, as the Linux JDK's are.
 */
final class FilePreferences extends AbstractPreferences {
    private static FilePreferences userRoot, systemRoot;

    static synchronized Preferences userTree() {
        if (userRoot == null) {
            String home = System.getProperty("java.util.prefs.userRoot", System.getProperty("user.home"));
            userRoot = root(new Tree(Path.of(home, ".java", ".userPrefs"), true));
        }
        return userRoot;
    }

    static synchronized Preferences systemTree() {
        if (systemRoot == null) {
            String dir = System.getProperty("java.util.prefs.systemRoot", "/etc/.java");
            systemRoot = root(new Tree(Path.of(dir, ".systemPrefs"), false));
        }
        return systemRoot;
    }

    private static FilePreferences root(Tree tree) {
        FilePreferences root = new FilePreferences(tree);
        Thread flush = new Thread(() -> {
            try {
                root.flush();
            } catch (BackingStoreException | RuntimeException e) {
                // A JVM that exits leaves what it cannot write, as the Linux JDK does.
            }
        }, "fws.prefs flush");
        Runtime.getRuntime().addShutdownHook(flush);
        return root;
    }

    /** One tree's file, the directory that holds it, and the lock its writers take. */
    private static final class Tree {
        final Path dir, file, lock;
        final Set<PosixFilePermission> dirMode, fileMode;

        Tree(Path dir, boolean user) {
            this.dir = dir;
            file = dir.resolve("prefs.properties");
            lock = dir.resolve(".lock");
            // The user's preferences are theirs alone; the system's are read by all.
            dirMode = PosixFilePermissions.fromString(user ? "rwx------" : "rwxr-xr-x");
            fileMode = PosixFilePermissions.fromString(user ? "rw-------" : "rw-r--r--");
        }

        Properties read() throws IOException {
            Properties p = new Properties();
            try (InputStream in = Files.newInputStream(file)) {
                p.load(in);
            } catch (NoSuchFileException e) {
                // No node of the tree has been written.
            }
            return p;
        }

        /**
         * Reads the file under the tree's lock, lets edit change what it
         * holds, writes it back in place of the old where edit says it
         * changed something, and returns what it holds.
         */
        synchronized Properties update(Predicate<Properties> edit) throws IOException {
            if (!Files.isDirectory(dir)) {
                Files.createDirectories(dir, PosixFilePermissions.asFileAttribute(dirMode));
            }
            // Closing the channel releases its lock.
            try (FileChannel ch = FileChannel.open(lock, StandardOpenOption.CREATE, StandardOpenOption.WRITE)) {
                ch.lock();
                Properties p = read();
                if (edit.test(p)) {
                    Path tmp = Files.createTempFile(dir, ".prefs", ".tmp");
                    try {
                        try (OutputStream out = Files.newOutputStream(tmp)) {
                            p.store(out, null);
                        }
                        Files.setPosixFilePermissions(tmp, fileMode);
                        Files.move(tmp, file, StandardCopyOption.REPLACE_EXISTING, StandardCopyOption.ATOMIC_MOVE);
                    } finally {
                        Files.deleteIfExists(tmp);
                    }
                }
                return p;
            }
        }
    }

    private final Tree tree;
    /** The node's keys as last read, with its changes since; null until first read. */
    private Map<String, String> cache;
    /** The node's changes not yet written, in order; a null value removes its key. */
    private final Map<String, String> changes = new LinkedHashMap<>();
    /** Whether the node is not yet in the file. */
    private boolean unsaved;

    private FilePreferences(Tree tree) {
        super(null, "");
        this.tree = tree;
    }

    private FilePreferences(FilePreferences parent, String name) {
        super(parent, name);
        tree = parent.tree;
        Properties p;
        try {
            p = tree.read();
        } catch (IOException e) {
            p = new Properties();
        }
        unsaved = !p.containsKey(nodeKey(absolutePath()));
        newNode = unsaved;
    }

    private static String nodeKey(String path) {
        return "N" + path;
    }

    private static String keyPrefix(String path) {
        return "K" + path.length() + ":" + path;
    }

    private Map<String, String> keys(Properties p) {
        String prefix = keyPrefix(absolutePath());
        Map<String, String> m = new TreeMap<>();
        for (String k : p.stringPropertyNames()) {
            if (k.startsWith(prefix)) {
                m.put(k.substring(prefix.length()), p.getProperty(k));
            }
        }
        return m;
    }

    private Map<String, String> cache() {
        if (cache == null) {
            Properties p;
            try {
                p = tree.read();
            } catch (IOException e) {
                // What cannot be read reads as nothing; a sync merges into the file.
                p = new Properties();
            }
            cache = keys(p);
        }
        return cache;
    }

    private Properties read() throws BackingStoreException {
        try {
            return tree.read();
        } catch (IOException e) {
            throw new BackingStoreException(e);
        }
    }

    private Properties update(Predicate<Properties> edit) throws BackingStoreException {
        try {
            return tree.update(edit);
        } catch (IOException e) {
            throw new BackingStoreException(e);
        }
    }

    @Override
    protected void putSpi(String key, String value) {
        cache().put(key, value);
        changes.put(key, value);
    }

    @Override
    protected String getSpi(String key) {
        return cache().get(key);
    }

    @Override
    protected void removeSpi(String key) {
        cache().remove(key);
        changes.put(key, null);
    }

    @Override
    protected String[] keysSpi() {
        return cache().keySet().toArray(new String[0]);
    }

    @Override
    protected String[] childrenNamesSpi() throws BackingStoreException {
        String path = absolutePath();
        String prefix = nodeKey(path.equals("/") ? path : path + "/");
        List<String> names = new ArrayList<>();
        for (String k : read().stringPropertyNames()) {
            if (k.startsWith(prefix) && k.length() > prefix.length() && k.indexOf('/', prefix.length()) < 0) {
                names.add(k.substring(prefix.length()));
            }
        }
        return names.toArray(new String[0]);
    }

    @Override
    protected AbstractPreferences childSpi(String name) {
        return new FilePreferences(this, name);
    }

    @Override
    protected void removeNodeSpi() throws BackingStoreException {
        // The node's children have been removed before it.
        String node = nodeKey(absolutePath()), prefix = keyPrefix(absolutePath());
        update(p -> p.keySet().removeIf(k -> k.equals(node) || ((String) k).startsWith(prefix)));
        changes.clear();
        cache = null;
    }

    @Override
    protected void syncSpi() throws BackingStoreException {
        if (!unsaved && changes.isEmpty()) {
            if (cache != null) {
                cache = keys(read());
            }
            return;
        }
        String path = absolutePath(), prefix = keyPrefix(path);
        Properties p = update(props -> {
            boolean changed = false;
            // The node, and the nodes above it, which another JVM may have removed.
            for (String at = path; !at.equals("/"); at = at.substring(0, Math.max(at.lastIndexOf('/'), 1))) {
                changed |= props.setProperty(nodeKey(at), "") == null;
            }
            for (Map.Entry<String, String> e : changes.entrySet()) {
                Object was = e.getValue() == null ? props.remove(prefix + e.getKey())
                        : props.setProperty(prefix + e.getKey(), e.getValue());
                changed |= !Objects.equals(was, e.getValue());
            }
            return changed;
        });
        changes.clear();
        unsaved = false;
        cache = keys(p);
    }

    @Override
    protected void flushSpi() throws BackingStoreException {
        syncSpi();
    }
}
