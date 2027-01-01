# Let home folders a repository already names pass

Slug: build-knows-the-home-folders-a-repository-holds
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Let home folders a repository already names pass

Slug: build-knows-the-home-folders-a-repository-holds

### Problem
A Build is refused at the commit when a line it adds holds a path inside a named user's home folder, even when the repository's committed files already hold many paths into that same folder. Editing one word of a scheduled job whose line names a service account's folder, or adding a second settings file beside ten that name it, ends with "refused to commit private information" after every check and the review have passed. Eight Builds of one repository stopped this way in one day, and a repeat cannot pass either. The refused lines made nothing known that the repository did not already say.

### Need
A path into a user's home folder on an added line counts as personal only when the text files committed at the Build's start hold no path into a home folder of that same user name. Binary files are excluded when checking what the repository holds. The user name is compared whole, upper and lower case alike.

What stays: a user name the repository does not hold yet is refused as today, with file and line and without the matched text. Lines the Build itself added do not count as held. Added file names and commit messages keep the existing check. Secrets, private network addresses and the person's private words are refused as today; a user name that is one of the person's private words is refused even when the repository already holds it. There are no settings or switches. A Build that adds no such path does no extra work. Each of the following keeps or gets a test: in a repository that names `builder`, the folders of `builder2` and `other` are refused; in a repository that names nobody, the same new path added in two files is refused in both; with `builder` in the private list it is refused although held; a name held only in a binary file is refused.

### Acceptance
1. In a repository whose committed text files hold a path into the home folder of `builder`, a Build that changes another word of that line commits.
2. In the same repository a Build that adds a new file with another path into the home folder of `builder` commits.
