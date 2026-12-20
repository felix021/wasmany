#include <jni.h>

static jint compute(JNIEnv *env, jclass cls, jobject buffer) {
    (void)cls;
    if ((*env)->GetDirectBufferCapacity(env, buffer) != sizeof(jint)) {
        return -1;
    }
    jint *value = (*env)->GetDirectBufferAddress(env, buffer);
    if (value == NULL) {
        return -2;
    }
    jint result = *value + 1;
    *value = result + 1;
    return result;
}

JNIEXPORT jint JNICALL JNI_OnLoad(JavaVM *vm, void *reserved) {
    (void)reserved;
    JNIEnv *env = NULL;
    if ((*vm)->GetEnv(vm, (void **)&env, JNI_VERSION_1_6) != JNI_OK || env == NULL) {
        return JNI_ERR;
    }
    jclass cls = (*env)->FindClass(env, "org/example/lazyjni/Main");
    if (cls == NULL) {
        return JNI_ERR;
    }
    const JNINativeMethod methods[] = {
        {"nativeCompute", "(Ljava/nio/ByteBuffer;)I", (void *)compute},
    };
    if ((*env)->RegisterNatives(env, cls, methods, 1) != JNI_OK) {
        return JNI_ERR;
    }
    return JNI_VERSION_1_6;
}
