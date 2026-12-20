package org.example.initstate;

public final class InitFailureProbe {
    private static int attempts;
    static void fail() {
        attempts++;
        throw new IllegalStateException("initializer failed");
    }

    public static class Broken {
        public static int value = 41;
        public static boolean flag = true;
        static { fail(); }
        public Broken() {}
        public static int call() { return value; }
    }

    public static class BrokenChild extends Broken {
        static { attempts += 100; }
    }

    public static class HealthyParent {
        public static int value = 42;
        public static int call() { return value; }
    }

    public static class BrokenSibling extends HealthyParent {
        static { fail(); }
    }

    public static int run() throws Exception {
        String name = "org.example.initstate.InitFailureProbe$Broken";
        Class<?> type = Class.forName(name, false, InitFailureProbe.class.getClassLoader());
        if (attempts != 0) return 1;
        try {
            Class.forName(name);
            return 2;
        } catch (ExceptionInInitializerError expected) {
            if (!(expected.getCause() instanceof IllegalStateException) ||
                    expected.getCause() != expected.getException()) return 3;
        }
        try {
            Class.forName(name);
            return 4;
        } catch (NoClassDefFoundError expected) {}
        if (Class.forName(name, false, InitFailureProbe.class.getClassLoader()) != type) return 5;
        try {
            int leaked = Broken.value;
            return leaked == 41 ? 6 : 7;
        } catch (NoClassDefFoundError expected) {}
        try {
            Broken.value = 0;
            return 8;
        } catch (NoClassDefFoundError expected) {}
        try {
            Broken.call();
            return 9;
        } catch (NoClassDefFoundError expected) {}
        try {
            new Broken();
            return 10;
        } catch (NoClassDefFoundError expected) {}
        try {
            type.getConstructor().newInstance();
            return 11;
        } catch (NoClassDefFoundError expected) {}
        try {
            type.newInstance();
            return 12;
        } catch (NoClassDefFoundError expected) {}
        try {
            type.getMethod("call").invoke(null);
            return 13;
        } catch (NoClassDefFoundError expected) {}
        try {
            type.getField("value").get(null);
            return 14;
        } catch (NoClassDefFoundError expected) {}
        try {
            type.getField("value").set(null, 0);
            return 15;
        } catch (NoClassDefFoundError expected) {}
        try {
            type.getField("value").getInt(null);
            return 16;
        } catch (NoClassDefFoundError expected) {}
        try {
            type.getField("value").setInt(null, 0);
            return 17;
        } catch (NoClassDefFoundError expected) {}
        try {
            type.getField("flag").getBoolean(null);
            return 18;
        } catch (NoClassDefFoundError expected) {}
        try {
            type.getField("flag").setBoolean(null, false);
            return 19;
        } catch (NoClassDefFoundError expected) {}
        try {
            new BrokenChild();
            return 20;
        } catch (NoClassDefFoundError expected) {}
        if (attempts != 1 || BrokenSibling.value != 42 || BrokenSibling.call() != 42) return 21;
        if (attempts != 1) return 22;
        return 42;
    }
}
