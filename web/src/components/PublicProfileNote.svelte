<script>
  /**
   * What a new account is told about its profile, in the one place it is
   * choosing the two things the profile shows
   * (docs/adr/2026-12-07-joining-says-where-you-are-listed.md).
   *
   * One component because signup has two doors (SignupComplete,
   * InviteLanding) and this sentence is a statement of what is public: two
   * copies would drift, and the one that drifted would be wrong about
   * somebody's privacy. Every clause is a property of GetUserProfile
   * (internal/handler/users.go): the page is readable signed out, it lists
   * visible member and admin rows, and follows never appear. Change one and
   * change the other.
   */
</script>

<p class="public-profile-note lt-muted">
  Your profile is public. It shows your name and the patches you are a member of.
  You can hide any membership. Patches you follow are never shown.
</p>

<style>
  .public-profile-note {
    font-size: 0.78rem;
    line-height: 1.5;
    margin-top: -0.4rem;
  }
</style>
