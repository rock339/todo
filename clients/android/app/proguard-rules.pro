# kotlinx.serialization 依赖生成的序列化器，保留相关类与注解信息。
-keepattributes *Annotation*, InnerClasses
-dontnote kotlinx.serialization.**

-keepclassmembers class com.todo.mobile.data.** {
    *** Companion;
}
-keepclasseswithmembers class com.todo.mobile.data.** {
    kotlinx.serialization.KSerializer serializer(...);
}
