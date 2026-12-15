package main

// The numbers of threads.com's persisted GraphQL requests. Meta's web page
// carries them in its public scripts and may change them with a release: when
// a request starts failing with « requête inconnue », this is the file to
// update (the name is the one found in the scripts, next to its number).
// Read in December 2026.

type requete struct{ nom, doc string }

var (
	// The inbox: the 10 most recent conversations, with the sequence number
	// the live feed starts from.
	reqBoite = requete{"WmiSlideResnapshotHandlerQuery", "29559341553695863"}
	// One conversation (people, name, state, last message).
	reqFil = requete{"WmiSlideAsyncFetchAndInsertThreadQuery", "29388825850773221"}
	// The 20 newest messages of a conversation, then the older ones.
	reqMessages      = requete{"BarcelonaMessageListContainerQuery", "28623612603984520"}
	reqMessagesAvant = requete{"BarcelonaMessageListPaginationQuery", "28774468508869920"}
	// The query the live feed runs on each change (given at subscription).
	reqDeltas = requete{"SlideUQPPDeltasQuery", "40578369201808141"}

	reqEnvoi        = requete{"WmiSlideTextMessageMutation", "29041643068870261"}
	reqReaction     = requete{"WmiSlideSetReactionMutation", "30181807461409156"}
	reqSansReaction = requete{"WmiSlideRemoveReactionMutation", "39784047317877706"}
	reqLu           = requete{"WmiSlideThreadMutationsMarkReadMutation", "28922846890740640"}
	reqRetirer      = requete{"WmiSlideUnsendForEveryoneMessageMutation", "29219538821013908"}
	reqModifier     = requete{"WmiSlideEditMessageMutation", "28882470164713864"}

	// People without a conversation: the account search, the profile card,
	// the « Message » button (may I?, then create). See personnes.go.
	reqChercher = requete{"useBarcelonaAccountSearchGraphQLDataSourceQuery", "29416896677921114"}
	reqPersonne = requete{"BarcelonaUserHovercardImplQuery", "29614359408202323"}
	reqDroit    = requete{"useBarcelonaNavigateToUserThread_EligibilityQuery", "29865997976317941"}
	reqCreer    = requete{"WmiSlideThreadMutationsCreate1To1Mutation", "29446472568377603"}

	pv                = "__relay_internal__pv__"
	drapeauQnA        = pv + "BarcelonaMessagesHasLiveChatQnArelayprovider"
	drapeauChatDirect = pv + "BarcelonaMessagesHasLiveChatMessagingrelayprovider"
)

// drapeauxFil: the page's switches for the message requests.
func drapeauxFil(v map[string]any) map[string]any {
	for nom, val := range map[string]bool{
		"BarcelonaIsMicgThreadOffProxyEnabled":          false,
		"BarcelonaMessagesHasLiveChatMessaging":         true,
		"BarcelonaHasWebFavicons":                       true,
		"BarcelonaHasLiveChatHostlessUI":                true,
		"BarcelonaLiveChatHasPostChatUpsell":            false,
		"BarcelonaMessagesHasFastFollows":               false,
		"BarcelonaMessagesHasLiveChatQnA":               true,
		"BarcelonaMessagesHasSnippetUnreadMessageCount": false,
		"BarcelonaMessagingHasMetaAIBot":                true,
	} {
		v[pv+nom+"relayprovider"] = val
	}
	return v
}
