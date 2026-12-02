package pipeline

func (r *Runner) registry() map[string]stepImpl {
	return map[string]stepImpl{
		Ingest:         {run: r.runIngest},
		ExtractAudio:   {key: r.keyExtractAudio, run: r.runExtractAudio},
		VAD:            {key: r.keyVAD, run: r.runVAD},
		Chunk:          {key: r.keyChunk, run: r.runChunk},
		ASR:            {key: r.keyASR, run: r.runASR},
		Normalise:      {key: r.keyNormalise, run: r.runNormalise},
		Align:          {key: r.keyAlign, run: r.runAlign, restore: r.restoreAlign},
		WebVTT:         {key: r.keyWebVTT, run: r.runWebVTT, restore: r.restoreWebVTT},
		HLSPackage:     {key: r.keyHLS, run: r.runHLS},
		ManifestUpdate: {run: r.runManifest},
		Embed:          {key: r.keyEmbed, run: r.runEmbed, restore: r.restoreEmbed},
		Chapters:       {key: r.keyChapters, run: r.runChapters, restore: r.restoreChapters},
		Translate:      {key: r.keyTranslate, run: r.runTranslate, restore: r.restoreTranslate},
		Quiz:           {key: r.keyQuiz, run: r.runQuiz, restore: r.restoreQuiz},
		Index:          {run: r.runIndex},
	}
}
