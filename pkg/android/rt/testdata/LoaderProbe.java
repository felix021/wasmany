package org.example.loader;

public final class LoaderProbe {
    private static int initializations;
    private static int initialize() { return ++initializations; }

    public static final class Target {
        static final int marker = initialize();
        public Target(Object ignored) {}
    }

    private static final class RejectingLoader extends ClassLoader {
        RejectingLoader() { super(null); }
        @Override public Class<?> loadClass(String name) throws ClassNotFoundException {
            throw new ClassNotFoundException(name);
        }
    }

    public static int run() throws Exception {
        String name = "org.example.loader.LoaderProbe$Target";
        ClassLoader loader = LoaderProbe.class.getClassLoader();
        Class<?> target = Class.forName(name, false, loader);
        if (target != loader.loadClass(name) || initializations != 0) return 1;
        if (Class.forName("[L" + name + ";", true, loader).getComponentType() != target ||
                initializations != 0) return 2;
        target.getConstructor(Object.class);
        try {
            target.getConstructor(String.class);
            return 3;
        } catch (NoSuchMethodException expected) {}
        try {
            Class.forName(name, false, new RejectingLoader());
            return 4;
        } catch (ClassNotFoundException expected) {}
        if (Class.forName(name) != target || initializations != 1) return 5;
        if (Class.forName(name) != target || initializations != 1) return 6;
        return 42;
    }
}
