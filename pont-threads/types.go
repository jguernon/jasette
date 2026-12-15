package main

// What threads.com returns (only the fields the bridge uses). Numbers arrive
// sometimes as numbers, sometimes as strings: entier and ident take both.

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
)

type entier int64

func (e *entier) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(bytes.TrimSpace(b)), `"`)
	if s == "" || s == "null" {
		return nil
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		*e = entier(n)
		return nil
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return err
	}
	*e = entier(f)
	return nil
}

type ident string

func (i *ident) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) > 0 && b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*i = ident(s)
		return nil
	}
	if string(b) != "null" {
		*i = ident(b)
	}
	return nil
}

type uri struct {
	URI string `json:"uri"`
	URL string `json:"url"`
}

type thPersonne struct {
	ID       ident  `json:"id"`
	Nom      string `json:"name"`
	Pseudo   string `json:"username"`
	Photo    string `json:"profile_pic_uri"`
	IGID     ident  `json:"igid"`
	UserDict *struct {
		ID ident `json:"id"`
	} `json:"user_dict"`
}

type thPage struct {
	Fin   string `json:"end_cursor"`
	Suite bool   `json:"has_next_page"`
}

type thMessages struct {
	Edges []struct {
		Node *thNoeudMsg `json:"node"`
	} `json:"edges"`
	Page thPage `json:"page_info"`
}

type thMembres struct {
	Nodes []struct {
		ID   ident       `json:"id"`
		Micg *thPersonne `json:"as_micg_interface"`
	} `json:"nodes"`
}

type thRecu struct {
	Qui     ident  `json:"participant_fbid"`
	Jusquau entier `json:"watermark_timestamp_ms"`
}

// thFil: a conversation (SlideThread).
type thFil struct {
	ID      ident     `json:"id"`
	Membres thMembres `json:"members"`
	Micg    *struct {
		Typename     string   `json:"__typename"`
		Dossier      string   `json:"folder"`
		Sorte        string   `json:"thread_type"`
		Temps        entier   `json:"timestamp_ms"`
		NonLu        *bool    `json:"is_unread"`
		Recus        []thRecu `json:"read_receipts"`
		Nom          string   `json:"thread_name"`
		Image        *uri     `json:"thread_image_with_fallback"`
		EtatEnDirect string   `json:"chat_state"`
	} `json:"as_micg_interface"`
	Messages *thMessages `json:"messages"`
}

type thReaction struct {
	Emoji string `json:"reaction"`
	Qui   ident  `json:"sender_fbid"`
}

// thNoeudMsg: a message (SlideMessage); what matters is in Micg.
type thNoeudMsg struct {
	ID   ident      `json:"id"`
	Type string     `json:"content_type"`
	Micg *thMessage `json:"as_micg_interface"`
}

type thMessage struct {
	ID        ident        `json:"message_id"`
	Fil       ident        `json:"thread_fbid"`
	De        ident        `json:"sender_fbid"`
	Auteur    *thPersonne  `json:"sender"`
	Temps     entier       `json:"timestamp_ms"`
	OTID      ident        `json:"offline_threading_id"`
	Transfere bool         `json:"is_forwarded"`
	Versions  []thVersion  `json:"msg_edit_history"`
	Repond    *thMessage   `json:"replied_to_message"`
	Reactions []thReaction `json:"reactions"`
	// Live chats: counts only.
	Comptes []struct {
		Nombre entier `json:"count"`
		Emoji  string `json:"reaction"`
		Moi    bool   `json:"viewer_is_reactor"`
	} `json:"reaction_counts"`
	Contenu *thContenu `json:"content"`
}

type thVersion struct {
	Corps string `json:"body"`
	Temps entier `json:"timestamp_ms"`
}

type thImage struct {
	Typename string `json:"__typename"`
	URL      string `json:"attachment_cdn_url"`
	Secours  string `json:"attachment_cdn_fallback_url"`
	Apercu   string `json:"preview_cdn_url"`
	W        entier `json:"width"`
	H        entier `json:"height"`
	PW       entier `json:"preview_width"`
	PH       entier `json:"preview_height"`
}

type thGIF struct {
	MP4    string `json:"attachment_mp4_url"`
	WebP   string `json:"attachment_webp_url"`
	Apercu string `json:"preview_cdn_url"`
	W      entier `json:"preview_width"`
	H      entier `json:"preview_height"`
}

type thCarte struct {
	Entete    string `json:"header_title_text"`
	Titre     string `json:"title_text"`
	SousTitre string `json:"subtitle_text"`
	Legende   string `json:"caption_body_text"`
	Cible     string `json:"target_url"`
	Image     *uri   `json:"preview_image"`
}

type thContenu struct {
	Typename string `json:"__typename"`
	Absent   *struct {
		Titre       string `json:"title"`
		Description string `json:"description"`
		Corps       string `json:"text_body"`
	} `json:"placeholder"`
	Corps     string    `json:"text_body"`
	Images    []thImage `json:"images"`
	Videos    []thImage `json:"videos"`
	GIFs      []thGIF   `json:"animated_media"`
	Melange   []thImage `json:"ordered_images_videos"`
	Cache     bool      `json:"should_hide_for_viewer"`
	Fragments []struct {
		Texte string `json:"plaintext"`
	} `json:"text_fragments"`
	CorpsCarte string   `json:"xma_text_body"`
	Carte      *thCarte `json:"xma"`
	// A shared Threads post.
	CorpsPartage string `json:"threads_post_share_text_body"`
	Publication  string `json:"threads_post_json"`
}

// thBoite: the inbox and where the live feed starts.
type thBoite struct {
	Seq        entier `json:"iris_inactive_subscription_uq_seq_id"`
	Instantane entier `json:"snapshot_timestamp_ms"`
	Fils       struct {
		Edges []struct {
			Node *thFil `json:"node"`
		} `json:"edges"`
	} `json:"threads_by_folder"`
}

// thDelta: one change from the live feed.
type thDelta struct {
	Typename  string      `json:"__typename"`
	Seq       entier      `json:"uq_seq_id"`
	NonJoint  bool        `json:"is_unjoined_preview"`
	Message   *thNoeudMsg `json:"message"`
	Fil       ident       `json:"thread_fbid"`
	MessageID ident       `json:"message_id"`
	Reaction  *thReaction `json:"reaction"`
	Edition   *thVersion  `json:"slide_edit_history_entry"`
	Recu      *thRecu     `json:"read_receipt"`
	Nom       string      `json:"thread_name"`
	Image     *uri        `json:"thread_image"`
	Dossier   string      `json:"folder"`
	Temps     entier      `json:"timestamp_ms"`
}
