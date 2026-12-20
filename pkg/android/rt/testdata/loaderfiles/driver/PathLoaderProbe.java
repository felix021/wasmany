package org.example.loaderfiles;

import dalvik.system.DexClassLoader;
import dalvik.system.DexFile;
import dalvik.system.PathClassLoader;
import java.io.IOException;

public final class PathLoaderProbe {
    private static int value(Class<?> type) throws Exception {
        return (Integer) type.getMethod("value").invoke(null);
    }

    public static int run() throws Exception {
        String prefix = "org.example.loaderfiles.";
        ClassLoader app = ClassLoader.getSystemClassLoader();
        ClassLoader parent = new PathClassLoader("dex files/parent.dex", app);
        Class<?> original = parent.loadClass(prefix + "Shared");
        if (original.getClassLoader() != parent || value(original) != 7) return 1;
        ClassLoader child = new DexClassLoader(
                "dex files/missing.dex:dex files/bundle.jar:dex files/bad.dex:dex files/extra.dex",
                null, null, parent);
        if (child.getParent() != parent || child.loadClass(prefix + "Shared") != original ||
                value(original) != 7) return 2;
        if (child.loadClass("java.lang.String") != String.class) return 3;
        int sum = 0;
        for (String part : new String[]{"Primary", "Secondary", "Extra"}) {
            Class<?> cls = Class.forName(prefix + part, true, child);
            if (cls.getClassLoader() != child) return 4;
            sum += value(cls);
        }
        try {
            app.loadClass(prefix + "Primary");
            return 5;
        } catch (ClassNotFoundException expected) {}
        try {
            parent.loadClass(prefix + "Secondary");
            return 6;
        } catch (ClassNotFoundException expected) {}
        try {
            DexFile.loadDex("dex files/missing.dex", "ignored.odex", 0);
            return 8;
        } catch (IOException expected) {}
        return sum + 1;
    }
}
