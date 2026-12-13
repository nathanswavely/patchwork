package handler

// The project part of the AI page (docs/adr/2026-10-20-the-site-says-where-ai-is.md).
// It ships in the binary and an instance cannot edit it, for the reason
// docs/adr/037 pins the lining: a deployment that could keep this page and
// change its facts would turn a disclosure into decoration. The stewards'
// part, which an instance does write, is stored separately
// (settings.KeyAIPageStewards).
//
// Every claim here is rendered from, or tested against, the thing it
// describes:
//
//   - {ai_crawlers} is middleware.AICrawlerNames(), and
//     TestAICrawlerNamesAreRefused proves each one is turned away;
//   - {outbound} is aiPageOutbound below, and
//     TestEveryOutboundCallerIsOnTheAIPage fails the build when the server
//     gains a way to reach another machine that this list does not name;
//   - TestNoAIServiceDependency fails when go.mod or web/package.json gains
//     a model provider's SDK.
//
// Its words are held like any other copy: SlopChop's copy-check fails CI on
// a string nobody has decided, and the ledger records which parts are a
// person's and which are AI wording a person kept.
//
// {quilt_name} is substituted at serve time, as in legal_defaults.go.
// {ai_disclosure} is whichever of the three paragraphs below matches the
// quilt's disclosure switch (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md),
// the way {usage_stats} is rendered into the privacy policy: the switch
// decides what the forms ask, so the page has to say which way it is set.
//
// Formatting: one line per paragraph and per list item. The frontend renders
// markdown with breaks:true, so a wrapped paragraph would render ragged.

const aiPageProject = `## Does AI touch anything users add, write, or share?

Patchwork doesn't use AI to evaluate, train on, or compile any user behavior or attributes. Patchwork is designed to be a human-first product. People have been successfully building community for millennia without AI, and while there may be AI tools that promise to help with things like moderation, aggregation, etc., extra caution is applied in this regard because society has not effectively negotiated equitable use of the technology. Patchwork is open source, so if you truly believe there is a particular AI tool that aligns with the mission, you are free to suggest. However be warned that you will need to make a case that goes beyond just "convenience" and consider the ethical and community-impact externalities.

The {quilt_name} server connects to other servers for these reasons and no others:

{outbound}

This list is built into the code, so a change that reaches out to anything else will cause the build to fail.

{ai_disclosure}

## Can AI companies take what is here?

Not as far as Patchwork can control. The site's robots.txt instructs these crawlers to stay away, and the server refuses these known crawlers:

{ai_crawlers}

If you know of any others, or any more sophisticated ways of preventing this, please reach out or suggest on the GitHub repo.

## Was this software built with AI?

Yes. Patchwork's code was written with help from AI coding tools. A person decides the mission, the design, how governance works, and which features exist. AI tools propose changes, write code, and review it. Simulated community members, played by AI, test the governance features and report what confused them. Nothing ships unless a person chooses to ship it. All code, whoever wrote it, is in the open source repository for anyone to evaluate.

The core of what visitors and newcomers read is written by a human: this page, the lining, the Label, and the pages that explain what Patchwork is and why it exists. A significant amount of copy, including the charter templates, the guides to how governance works, the privacy policy, and the buttons and messages around them, was drafted with AI and reviewed by a human. If possible, these should be more critically examined, critiqued, and even rewritten by human experts on governance and community building. If you are interested in helping, please reach out or better yet, contribute to the project yourself.

The project's repository has [a public record of who wrote each string](https://github.com/nathanswavely/patchwork/blob/main/copy/REPORT.md) a visitor can read.`

// aiPageOutbound is every way the running server reaches another machine,
// and what the page says about each. Files are repository paths; the test
// scans the source for outbound calls and fails on any file not listed here
// or in its short list of exemptions (a healthcheck to itself, a command an
// operator runs by hand). A call into eventsource's fetching functions
// counts as an outbound call from the caller's file, so every caller is
// listed beside the reason it goes out for.
var aiPageOutbound = []struct {
	Files []string
	Says  string
}{
	{
		[]string{"internal/ap/delivery.go", "internal/ap/remote.go"},
		"If federation is enabled, other fediverse servers to send public posts to followers and read public keys.",
	},
	{
		[]string{
			"internal/eventsource/fetch.go",
			"internal/handler/event_sources.go", // a patch's sources (Sync)
			"internal/handler/aggregators.go",   // shared calendars (SyncAggregator, Sync)
			"internal/handler/unclaimed.go",     // a suggested calendar (Probe, Sync)
			"internal/handler/outreach.go",      // an introduction's website (Classify)
			"cmd/patchwork/main.go",             // the hourly sync (StartWorker)
		},
		"Calendars a patch has connected, shared calendars the stewards have added, and a calendar suggested with a new patch, to read their events. A patch's own website, when the stewards prepare an introduction to it, to see whether it publishes a calendar.",
	},
	{
		[]string{"internal/handler/claims.go"},
		"A patch's own website and domain records when someone claims the patch for confirmation of ownership.",
	},
	{
		[]string{"internal/handler/update_check.go"},
		"If the stewards have turned on update checks, the place Patchwork's releases are published, once a day, to see whether a newer version exists. The request says nothing about this quilt.",
	},
	{
		[]string{"internal/mail/mail.go"},
		"The mail server the stewards set up, to send sign-in links, the notifications you turn on, and invitations a patch's admins send.",
	},
}

// The three states of the disclosure paragraph. Each one describes what the
// forms do under that setting; change the forms and change these.
const (
	aiDisclosureOffText      = `**Labels.** {quilt_name} does not ask people whether AI made what they post. The stewards have turned that question off.`
	aiDisclosureOptionalText = `**Labels.** When someone posts an event, a proposal, a notice, a charter change, a patch description, or an image link, they are provided a disclosure form asking whether AI made it. Answering is optional. Anything its author says AI made carries a "Made with AI" tag. A patch can also say that its work relies on AI, and any user can hide those patches from your own browsing in your account settings.`
	aiDisclosureRequiredText = `**Labels.** When someone posts an event, a proposal, a notice, a charter change, a patch description, or an image link, a form requires them to disclose whether AI made it. Anything its author says AI made carries a "Made with AI" tag. A patch can also say that its work relies on AI, and users can hide those patches from your own browsing in your account settings.`
)
