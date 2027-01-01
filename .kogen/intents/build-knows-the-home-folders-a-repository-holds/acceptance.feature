Feature: Home folders a repository already names pass

  # model: none — the held names are read once from the fixed starting commit; there is no state, order or concurrency
  # "What stays: a user name the repository does not hold yet is refused as today, with file and line and without the matched text."
  # "Added file names and commit messages keep the existing check."
  # "Secrets, private network addresses and the person's private words are refused as today; a user name that is one of the person's private words is refused even when the repository already holds it."

  Scenario: Another word changes on a line that names a held home folder
    Given build-knows-the-home-folders-a-repository-holds: committed text files hold a path into the home folder of "builder"
    When build-knows-the-home-folders-a-repository-holds: a Build changes another word of that line
    Then build-knows-the-home-folders-a-repository-holds: the Build commits the change

  Scenario: A new file names the held home folder
    Given build-knows-the-home-folders-a-repository-holds: committed text files hold a path into the home folder of "builder"
    When build-knows-the-home-folders-a-repository-holds: a Build adds a new file with another path into the home folder of "builder"
    Then build-knows-the-home-folders-a-repository-holds: the Build commits the change
