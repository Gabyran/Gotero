package itemdata

import "testing"

func TestIsTitleTransformField(t *testing.T) {
	tests := []struct {
		field string
		want  bool
	}{
		{"title", true},
		{"shortTitle", true},
		{"publicationTitle", true},
		{"bookTitle", true},
		{"proceedingsTitle", true},
		{"", false},
		{"abstractNote", false},
		{"DOI", false},
		{"url", false},
		{"date", false},
		{"extra", false},
		{"series", false},
		{"publisher", false},
		{"Title", false},
		{"title ", false},
	}
	for _, tc := range tests {
		if got := IsTitleTransformField(tc.field); got != tc.want {
			t.Errorf("IsTitleTransformField(%q) = %v, want %v", tc.field, got, tc.want)
		}
	}
}

func TestToTitleCase(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"empty", "", ""},
		{"spaces", "   ", "   "},
		{"single minor word", "the", "The"},
		{"single article a", "a", "A"},
		{"trailing minor for", "waiting for", "Waiting For"},
		{"trailing minor on", "turn the light on", "Turn the Light On"},
		{"trailing minor from", "where are you from", "Where Are You From"},
		{"articles and prepositions", "the quick brown fox jumps over the lazy dog", "The Quick Brown Fox Jumps over the Lazy Dog"},
		{"a tale of two cities", "a tale of two cities", "A Tale of Two Cities"},
		{"an into of", "an inquiry into the nature of things", "An Inquiry into the Nature of Things"},
		{"conjunction and", "war and peace", "War and Peace"},
		{"conjunction but", "good but brief", "Good but Brief"},
		{"preposition for", "search for meaning", "Search for Meaning"},
		{"conjunction nor", "neither here nor there", "Neither Here nor There"},
		{"conjunction or", "dead or alive", "Dead or Alive"},
		{"conjunction so", "small so fast", "Small so Fast"},
		{"conjunction yet", "old yet useful", "Old yet Useful"},
		{"preposition as", "working as intended", "Working as Intended"},
		{"preposition at", "home at last", "Home at Last"},
		{"preposition by", "step by step", "Step by Step"},
		{"preposition in", "life in motion", "Life in Motion"},
		{"preposition off", "power off switch", "Power off Switch"},
		{"preposition per", "miles per hour", "Miles per Hour"},
		{"preposition to", "guide to success", "Guide to Success"},
		{"preposition up", "look up high", "Look up High"},
		{"preposition via", "travel via rail", "Travel via Rail"},
		{"preposition vs dot", "cats vs. dogs", "Cats vs. Dogs"},
		{"preposition vs", "cats vs dogs", "Cats vs Dogs"},
		{"preposition with", "learn with joy", "Learn with Joy"},
		{"preposition from", "notes from underground", "Notes from Underground"},
		{"colon subtitle", "deep learning: a survey of the field", "Deep Learning: A Survey of the Field"},
		{"question subtitle", "is AI ready? a case study", "Is AI Ready? A Case Study"},
		{"exclamation subtitle", "watch out! a new wave", "Watch Out! A New Wave"},
		{"em dash spaced subtitle", "neural networks — a brief overview", "Neural Networks — A Brief Overview"},
		{"em dash tight subtitle", "neural networks—a brief overview", "Neural Networks—A Brief Overview"},
		{"double hyphen spaced subtitle", "neural networks -- a brief overview", "Neural Networks -- A Brief Overview"},
		{"double hyphen tight subtitle", "neural networks--a brief overview", "Neural Networks--A Brief Overview"},
		{"colon trailing minor", "title: the", "Title: The"},
		{"hyphen state of the art", "state-of-the-art methods", "State-of-the-Art Methods"},
		{"hyphen in depth and step by step", "in-depth analysis of step-by-step guides", "In-Depth Analysis of Step-by-Step Guides"},
		{"hyphen trailing minor", "a guide to follow-up", "A Guide to Follow-Up"},
		{"hyphen middle minor", "follow-up study", "Follow-up Study"},
		{"hyphen ordinary parts", "self-supervised pre-training", "Self-Supervised Pre-Training"},
		{"acronyms and mixed proper nouns", "from DNA to mRNA: COVID-19 vaccine design on iOS and macOS using LaTeX and LLM", "From DNA to mRNA: COVID-19 Vaccine Design on iOS and macOS Using LaTeX and LLM"},
		{"pH and 3D", "effect of pH on 3D protein folding", "Effect of pH on 3D Protein Folding"},
		{"leading mixed proper noun", "iOS and macOS: an introduction to pH and mRNA", "iOS and macOS: An Introduction to pH and mRNA"},
		{"acronym possessive", "LLM's role in 3D vision", "LLM's Role in 3D Vision"},
		{"contraction", "don't stop learning", "Don't Stop Learning"},
		{"ordinal number", "21st century skills", "21st Century Skills"},
		{"pure chinese", "基于大语言模型的综述", "基于大语言模型的综述"},
		{"mixed chinese tight tokens", "论pH值对DNA的影响", "论pH值对DNA的影响"},
		{"mixed chinese subtitle", "基于 LLM 与 mRNA 的 COVID-19 研究：a systematic review", "基于 LLM 与 mRNA 的 COVID-19 研究：A Systematic Review"},
		{"mixed chinese proper nouns", "面向 iOS 与 macOS 的 LaTeX 排版工具", "面向 iOS 与 macOS 的 LaTeX 排版工具"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := ToTitleCase(tc.in); got != tc.want {
				t.Errorf("ToTitleCase(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestToSentenceCase(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"empty", "", ""},
		{"basic title case", "The Quick Brown Fox Jumps over the Lazy Dog", "The quick brown fox jumps over the lazy dog"},
		{"a tale of two cities", "A Tale of Two Cities", "A tale of two cities"},
		{"waiting for", "Waiting For", "Waiting for"},
		{"colon subtitle minor", "Deep Learning: A Survey of the Field", "Deep learning: A survey of the field"},
		{"colon subtitle article", "Deep Learning: The Future of Science", "Deep learning: The future of science"},
		{"question subtitle", "Is AI Ready? A Case Study", "Is AI ready? A case study"},
		{"exclamation subtitle", "Watch Out! A New Wave", "Watch out! A new wave"},
		{"em dash spaced subtitle", "Neural Networks — A Brief Overview", "Neural networks — A brief overview"},
		{"em dash tight subtitle", "Neural Networks—A Brief Overview", "Neural networks—A brief overview"},
		{"double hyphen subtitle", "Neural Networks -- A Brief Overview", "Neural networks -- A brief overview"},
		{"hyphen compound", "State-of-the-Art Methods for COVID-19", "State-of-the-art methods for COVID-19"},
		{"hyphen mixed proper noun", "mRNA-Based Vaccines for COVID-19", "mRNA-based vaccines for COVID-19"},
		{"hyphen after colon", "Deep Learning: State-of-the-Art Methods", "Deep learning: State-of-the-art methods"},
		{"acronyms and mixed proper nouns", "From DNA to mRNA: COVID-19 Vaccine Design on iOS and macOS Using LaTeX and LLM", "From DNA to mRNA: COVID-19 vaccine design on iOS and macOS using LaTeX and LLM"},
		{"pH and 3D", "Effect of pH on 3D Protein Folding", "Effect of pH on 3D protein folding"},
		{"leading mixed proper noun", "iOS and macOS: An Introduction to pH and mRNA", "iOS and macOS: An introduction to pH and mRNA"},
		{"leading acronym", "LLM for All", "LLM for all"},
		{"contraction", "Don't Stop Believing", "Don't stop believing"},
		{"middle capitalized article a", "A Study of A Method", "A study of a method"},
		{"pure chinese", "基于大语言模型的综述", "基于大语言模型的综述"},
		{"mixed chinese tight tokens", "论pH值对DNA的影响", "论pH值对DNA的影响"},
		{"mixed chinese subtitle", "基于 LLM 与 mRNA 的 COVID-19 研究：A Systematic Review", "基于 LLM 与 mRNA 的 COVID-19 研究：A systematic review"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := ToSentenceCase(tc.in); got != tc.want {
				t.Errorf("ToSentenceCase(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}
