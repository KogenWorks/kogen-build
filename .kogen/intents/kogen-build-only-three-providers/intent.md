# Stop using removed providers in kogen-build

Slug: kogen-build-only-three-providers
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Stop using removed providers in kogen-build

Slug: kogen-build-only-three-providers

### Problem

Only ChatGPT, Claude and Gemini are supported. kogen-build still forwards a role base address and its tests and drivers build with openai-compatible, so the coming removal from the shared components would break it.

### Need

kogen-build forwards no base address for a role and neither offers, names nor tests a removed provider (supergrok, openai-compatible, messages-compatible). Tests that used a removed provider as a stand-in, other than the files of earlier Intents, use a supported one through the existing loopback test settings.

ChatGPT, Claude and Gemini behave as before. This runs against the current pinned components; it moves no pin. Earlier accepted behaviour that names a removed provider is replaced by this request. Files that belong to earlier Intents stay as they are, even where they name a removed provider: their records and also their step files and drivers under features/steps.

### Acceptance

- A base address configured for a role is not sent anywhere by kogen-build.
- Outside the files of earlier Intents (their records and their step files and drivers under features/steps), the repository names no removed provider.
- No file of an earlier Intent is changed.
- All checks pass.
