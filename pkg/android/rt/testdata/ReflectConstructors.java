package org.example.reflect;

import java.lang.reflect.Constructor;
import java.lang.reflect.InvocationTargetException;

public final class ReflectConstructors {
    public static final class Target {
        static final int seed = initialValue();
        final int value;

        static int initialValue() { return 42; }

        public Target(Object x, boolean valid) {
            if (!valid) throw new IllegalStateException("constructor failure");
            value = x == null ? seed : -1;
        }

        public Target(Object[] values, long factor) {
            value = values.length * (int) factor;
        }

        public Target(int[] values) { value = values[0]; }

        private Target(String unused) { value = 7; }
    }

    public static int run() throws Exception {
        Constructor<Target> flag = Target.class.getConstructor(Object.class, boolean.class);
        Constructor<Target> declaredFlag = Target.class.getDeclaredConstructor(Object.class, boolean.class);
        if (flag.newInstance(null, true).value != 42 || declaredFlag.newInstance(null, true).value != 42) return 1;
        Constructor<Target> array = Target.class.getConstructor(Object[].class, long.class);
        if (array.newInstance(new String[]{"a", "b"}, Integer.valueOf(21)).value != 42) return 2;
        Constructor<Target> ints = Target.class.getConstructor(int[].class);
        if (ints.newInstance(new int[]{42}).value != 42) return 3;
        Constructor<Target> hidden = Target.class.getDeclaredConstructor(String.class);
        hidden.setAccessible(true);
        if (hidden.newInstance("private").value != 7) return 4;
        try {
            Target.class.getConstructor(String.class);
            return 5;
        } catch (NoSuchMethodException expected) {}
        try {
            Target.class.getConstructor(Object.class, Boolean.class);
            return 6;
        } catch (NoSuchMethodException expected) {}
        try {
            flag.newInstance(null, false);
            return 7;
        } catch (InvocationTargetException expected) {
            if (!(expected.getTargetException() instanceof IllegalStateException)) return 8;
        }
        try {
            flag.newInstance("missing");
            return 9;
        } catch (IllegalArgumentException expected) {}
        try {
            flag.newInstance("wrong type", Integer.valueOf(1));
            return 10;
        } catch (IllegalArgumentException expected) {}
        try {
            ints.newInstance(new long[]{42});
            return 11;
        } catch (IllegalArgumentException expected) {}
        try {
            array.newInstance(new int[]{42}, Long.valueOf(1));
            return 12;
        } catch (IllegalArgumentException expected) {}
        return 42;
    }
}
