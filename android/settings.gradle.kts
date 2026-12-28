pluginManagement { repositories { google(); mavenCentral(); gradlePluginPortal() } }
dependencyResolutionManagement {
    repositoriesMode.set(RepositoriesMode.FAIL_ON_PROJECT_REPOS)
    repositories { google(); mavenCentral(); maven("https://maven.mozilla.org/maven2/") { content { includeGroup("org.mozilla.geckoview"); includeGroup("org.mozilla.telemetry"); includeGroup("org.mozilla.appservices") } } }
}
rootProject.name = "Pagehound"
include(":app")
