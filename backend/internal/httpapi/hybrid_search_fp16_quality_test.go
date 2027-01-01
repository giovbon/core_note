package httpapi

import (
	"context"
	"math"
	"sort"
	"testing"

	"example.com/notes-core/backend/internal/semantic"
)

type fp16RankingEntry struct {
	id    int
	score float64
}

// assertFloat16RealModelRankingFidelity compares compact and float32 scoring
// using vectors produced by the actual configured Model2Vec worker. It does
// not write either format to note_embeddings or change production search.
func assertFloat16RealModelRankingFidelity(t *testing.T, indexer *semantic.Indexer) {
	t.Helper()
	if indexer == nil {
		t.Fatal("real-model FP16 evaluation requires the semantic worker")
	}

	type topic struct {
		name    string
		details []string
		query   string
	}
	topics := []topic{
		{
			name: "Ar-condicionado e climatização",
			details: []string{
				"O aparelho split liga e ventila, mas não resfria o ambiente; verificar filtro, serpentina e compressor.",
				"A manutenção preventiva inclui higienizar evaporadora, condensadora, dreno e conferir vazamento do fluido refrigerante.",
				"Um termostato com leitura incorreta pode interromper o ciclo de refrigeração antes de atingir a temperatura desejada.",
				"A baixa pressão do gás refrigerante pode indicar vazamento e reduzir a capacidade de troca térmica do sistema.",
				"Ruídos na unidade externa podem estar relacionados ao ventilador, rolamentos, fixação ou funcionamento do compressor.",
				"A limpeza regular dos filtros melhora o fluxo de ar e evita sobrecarga na unidade de climatização.",
			},
			query: "Como descobrir por que o ar-condicionado funciona mas não consegue gelar o cômodo?",
		},
		{
			name: "SQLite e mecanismos de busca",
			details: []string{
				"O índice FTS5 permite pesquisar texto integral e ordenar documentos pela relevância lexical.",
				"Uma transação SQLite agrupa alterações e evita que leitores observem estados parcialmente atualizados.",
				"Índices compostos ajudam consultas que filtram simultaneamente pelo identificador do modelo e pela dimensão do vetor.",
				"WAL melhora a convivência entre leitores e escritores, embora continue existindo apenas um escritor por vez.",
				"Uma consulta híbrida combina candidatos textuais com similaridade vetorial e depois funde as posições.",
				"Analisar EXPLAIN QUERY PLAN ajuda a identificar varreduras desnecessárias e índices que não estão sendo usados.",
			},
			query: "Como otimizar consultas SQL e índices do SQLite para pesquisa textual e semântica?",
		},
		{
			name: "Jardinagem e cultivo de plantas",
			details: []string{
				"A frequência de rega depende da espécie, da drenagem do vaso, da temperatura e da umidade do substrato.",
				"Composto orgânico melhora a estrutura do solo e libera nutrientes durante a decomposição.",
				"Folhas amareladas podem indicar excesso de água, deficiência nutricional ou iluminação inadequada.",
				"A poda de formação remove ramos que crescem para dentro e melhora a circulação de ar na copa.",
				"Vasos com furos de drenagem reduzem o risco de raízes permanecerem encharcadas por muito tempo.",
				"A propagação por estacas usa segmentos saudáveis do caule para produzir novas mudas.",
			},
			query: "Quais cuidados ajudam a manter plantas saudáveis em vasos dentro de casa?",
		},
		{
			name: "Panificação e preparo de alimentos",
			details: []string{
				"A fermentação da massa depende da atividade do fermento, da temperatura e do tempo de descanso.",
				"A hidratação da farinha altera a elasticidade, a estrutura do glúten e a abertura dos alvéolos do pão.",
				"O pré-aquecimento do forno ajuda a criar expansão inicial e uma crosta bem desenvolvida.",
				"Uma balança de cozinha permite repetir receitas com proporções consistentes entre farinha e água.",
				"A sova desenvolve a rede de glúten e melhora a capacidade da massa de reter os gases da fermentação.",
				"O resfriamento sobre uma grade evita que o vapor deixe a base do pão úmida depois de assado.",
			},
			query: "Como controlar fermentação, hidratação e temperatura para fazer pão caseiro?",
		},
		{
			name: "Git, integração contínua e desenvolvimento",
			details: []string{
				"Um workflow do GitHub Actions pode executar testes e publicar uma imagem Docker após commits na branch principal.",
				"Commits pequenos e mensagens objetivas facilitam revisar alterações e localizar regressões.",
				"Testes automatizados verificam contratos e comportamentos antes de integrar uma mudança ao projeto.",
				"Uma imagem multi-plataforma pode ser construída com Docker Buildx para arquiteturas diferentes.",
				"Branches protegidas e verificações obrigatórias reduzem o risco de integrar código que não compila.",
				"Um pipeline eficiente executa apenas os conjuntos de testes relacionados aos arquivos alterados.",
			},
			query: "Como organizar CI no GitHub para testar e publicar imagens Docker automaticamente?",
		},
		{
			name: "Livros digitais e formatos de documentos",
			details: []string{
				"EPUB organiza capítulos em documentos XHTML e usa um arquivo de navegação para montar o sumário.",
				"Um leitor de livros digitais deve respeitar margens, largura de leitura e escala tipográfica.",
				"Metadados OPF armazenam título, autor, idioma e identificadores de uma publicação eletrônica.",
				"Converter um documento para texto pesquisável exige preservar títulos, parágrafos e a ordem do conteúdo.",
				"Capítulos longos podem ser divididos em seções para facilitar navegação e retomada da leitura.",
				"Uma capa incorporada ao pacote EPUB precisa ser declarada corretamente no manifesto do documento.",
			},
			query: "Como funciona a estrutura interna de um arquivo EPUB e a navegação entre capítulos?",
		},
		{
			name: "Rede doméstica e serviços pessoais",
			details: []string{
				"Um servidor DNS local resolve nomes de dispositivos e serviços dentro da rede doméstica.",
				"Um túnel reverso permite publicar uma aplicação sem abrir diretamente uma porta de entrada no roteador.",
				"Volumes persistentes mantêm bancos de dados e arquivos quando um container Docker é recriado.",
				"Uma reserva DHCP associa um endereço IP previsível ao endereço físico de um dispositivo.",
				"Monitorar CPU, memória e armazenamento ajuda a detectar serviços que consomem recursos em excesso.",
				"Backups periódicos precisam ser testados para garantir que os arquivos podem ser restaurados.",
			},
			query: "Quais práticas ajudam a manter serviços Docker e armazenamento confiáveis em um servidor doméstico?",
		},
		{
			name: "Finanças pessoais e orçamento",
			details: []string{
				"Um orçamento mensal distribui a renda entre despesas fixas, variáveis, metas e reservas.",
				"Conciliar extratos bancários com lançamentos ajuda a encontrar transações ausentes ou duplicadas.",
				"Uma categoria de despesas permite comparar quanto foi gasto em alimentação, transporte e moradia.",
				"Uma reserva de emergência deve considerar despesas essenciais e a estabilidade da renda.",
				"Compras parceladas comprometem parte da renda futura e precisam aparecer nos meses correspondentes.",
				"Revisar assinaturas recorrentes ajuda a identificar serviços pouco utilizados e reduzir custos contínuos.",
			},
			query: "Como acompanhar gastos mensais, categorias e lançamentos para controlar um orçamento doméstico?",
		},
	}

	documents := make([]string, 0, len(topics)*6)
	for _, item := range topics {
		for _, detail := range item.details {
			documents = append(documents, item.name+". "+detail)
		}
	}
	queries := make([]string, 0, len(topics))
	for _, item := range topics {
		queries = append(queries, item.query)
	}

	documentVectors := embedTextsInBatches(t, indexer, documents)
	queryVectors, err := indexer.EmbedTextsContext(context.Background(), queries)
	if err != nil {
		t.Fatalf("embed real-model queries: %v", err)
	}
	if len(documentVectors) != len(documents) || len(queryVectors) != len(queries) {
		t.Fatalf("real-model output counts: documents=%d/%d queries=%d/%d",
			len(documentVectors), len(documents), len(queryVectors), len(queries))
	}

	normalizedDocuments := make([][]float32, len(documentVectors))
	compactDocuments := make([][]byte, len(documentVectors))
	totalFloat32Bytes := 0
	totalFloat16Bytes := 0
	for index, vector := range documentVectors {
		normalized, ok := semantic.NormalizeVector(vector)
		if !ok {
			t.Fatalf("normalize document vector %d", index)
		}
		normalizedDocuments[index] = normalized
		float32Bytes := semantic.EncodeVector(normalized)
		float16Bytes, ok := semantic.EncodeVectorFloat16(normalized)
		if !ok {
			t.Fatalf("encode document vector %d as FP16", index)
		}
		compactDocuments[index] = float16Bytes
		totalFloat32Bytes += len(float32Bytes)
		totalFloat16Bytes += len(float16Bytes)
	}

	var totalAbsoluteError, maximumAbsoluteError float64
	var totalDotAbsoluteError, maximumDotAbsoluteError float64
	totalScores := 0
	top10Matches, top10Slots := 0, 0
	top20Matches, top20Slots := 0, 0
	top10DotMatches, top10DotSlots := 0, 0
	top20DotMatches, top20DotSlots := 0, 0
	for queryIndex, rawQuery := range queryVectors {
		query, ok := semantic.NormalizeVector(rawQuery)
		if !ok {
			t.Fatalf("normalize query vector %d", queryIndex)
		}
		float32Ranking := make([]fp16RankingEntry, len(documents))
		float32DotRanking := make([]fp16RankingEntry, len(documents))
		float16Ranking := make([]fp16RankingEntry, len(documents))
		float16DotRanking := make([]fp16RankingEntry, len(documents))
		for documentIndex, vector := range normalizedDocuments {
			float32Score := semantic.CosineSimilarity(query, vector)
			float32DotScore, valid := semantic.DotProductNormalizedEncoded(query, semantic.EncodeVector(vector))
			if !valid {
				t.Fatalf("score FP32 dot document %d for query %d", documentIndex, queryIndex)
			}
			float16Score, valid := semantic.CosineSimilarityFloat16Encoded(query, compactDocuments[documentIndex])
			if !valid {
				t.Fatalf("score FP16 cosine document %d for query %d", documentIndex, queryIndex)
			}
			float16DotScore, valid := semantic.DotProductNormalizedFloat16Encoded(query, compactDocuments[documentIndex])
			if !valid {
				t.Fatalf("score FP16 dot document %d for query %d", documentIndex, queryIndex)
			}

			absoluteError := math.Abs(float32Score - float16Score)
			dotAbsoluteError := math.Abs(float32DotScore - float16DotScore)
			totalAbsoluteError += absoluteError
			totalDotAbsoluteError += dotAbsoluteError
			totalScores++
			if absoluteError > maximumAbsoluteError {
				maximumAbsoluteError = absoluteError
			}
			if dotAbsoluteError > maximumDotAbsoluteError {
				maximumDotAbsoluteError = dotAbsoluteError
			}

			float32Ranking[documentIndex] = fp16RankingEntry{id: documentIndex, score: float32Score}
			float32DotRanking[documentIndex] = fp16RankingEntry{id: documentIndex, score: float32DotScore}
			float16Ranking[documentIndex] = fp16RankingEntry{id: documentIndex, score: float16Score}
			float16DotRanking[documentIndex] = fp16RankingEntry{id: documentIndex, score: float16DotScore}
		}

		sort.Slice(float32Ranking, func(i, j int) bool {
			if float32Ranking[i].score == float32Ranking[j].score {
				return float32Ranking[i].id < float32Ranking[j].id
			}
			return float32Ranking[i].score > float32Ranking[j].score
		})
		sort.Slice(float16Ranking, func(i, j int) bool {
			if float16Ranking[i].score == float16Ranking[j].score {
				return float16Ranking[i].id < float16Ranking[j].id
			}
			return float16Ranking[i].score > float16Ranking[j].score
		})
		sort.Slice(float32DotRanking, func(i, j int) bool {
			if float32DotRanking[i].score == float32DotRanking[j].score {
				return float32DotRanking[i].id < float32DotRanking[j].id
			}
			return float32DotRanking[i].score > float32DotRanking[j].score
		})
		sort.Slice(float16DotRanking, func(i, j int) bool {
			if float16DotRanking[i].score == float16DotRanking[j].score {
				return float16DotRanking[i].id < float16DotRanking[j].id
			}
			return float16DotRanking[i].score > float16DotRanking[j].score
		})

		top10Matches += fp16TopKOverlap(float32Ranking, float16Ranking, 10)
		top10Slots += 10
		top20Matches += fp16TopKOverlap(float32Ranking, float16Ranking, 20)
		top20Slots += 20
		top10DotMatches += fp16TopKOverlap(float32DotRanking, float16DotRanking, 10)
		top10DotSlots += 10
		top20DotMatches += fp16TopKOverlap(float32DotRanking, float16DotRanking, 20)
		top20DotSlots += 20
	}

	meanAbsoluteError := totalAbsoluteError / float64(totalScores)
	meanDotAbsoluteError := totalDotAbsoluteError / float64(totalScores)
	top10Overlap := float64(top10Matches) / float64(top10Slots)
	top20Overlap := float64(top20Matches) / float64(top20Slots)
	top10DotOverlap := float64(top10DotMatches) / float64(top10DotSlots)
	top20DotOverlap := float64(top20DotMatches) / float64(top20DotSlots)
	t.Logf("model=%s dimensions=%d documents=%d queries=%d cosine_mean_error=%.8f cosine_max_error=%.8f cosine_top10=%.2f%% cosine_top20=%.2f%% dot_mean_error=%.8f dot_max_error=%.8f dot_top10=%.2f%% dot_top20=%.2f%% bytes_float32=%d bytes_float16=%d storage_reduction=%.2f%%",
		semantic.ModelID, len(normalizedDocuments[0]), len(documents), len(queries),
		meanAbsoluteError, maximumAbsoluteError, top10Overlap*100, top20Overlap*100,
		meanDotAbsoluteError, maximumDotAbsoluteError, top10DotOverlap*100, top20DotOverlap*100,
		totalFloat32Bytes, totalFloat16Bytes,
		(1-float64(totalFloat16Bytes)/float64(totalFloat32Bytes))*100,
	)

	if totalFloat16Bytes*2 != totalFloat32Bytes {
		t.Fatalf("FP16 bytes = %d, expected exactly half of FP32 bytes = %d", totalFloat16Bytes, totalFloat32Bytes)
	}
	if meanAbsoluteError > 0.00005 {
		t.Errorf("mean cosine score error = %.8f, exceeds 0.00005", meanAbsoluteError)
	}
	if maximumAbsoluteError > 0.0002 {
		t.Errorf("maximum cosine score error = %.8f, exceeds 0.0002", maximumAbsoluteError)
	}
	if top10Overlap < 0.98 || top20Overlap < 0.98 {
		t.Errorf("cosine Top-K overlap = %.2f%% / %.2f%%, want at least 98%%", top10Overlap*100, top20Overlap*100)
	}
	if meanDotAbsoluteError > 0.00005 {
		t.Errorf("mean normalized-dot score error = %.8f, exceeds 0.00005", meanDotAbsoluteError)
	}
	if maximumDotAbsoluteError > 0.0002 {
		t.Errorf("maximum normalized-dot score error = %.8f, exceeds 0.0002", maximumDotAbsoluteError)
	}
	if top10DotOverlap < 0.98 || top20DotOverlap < 0.98 {
		t.Errorf("normalized-dot Top-K overlap = %.2f%% / %.2f%%, want at least 98%%", top10DotOverlap*100, top20DotOverlap*100)
	}
}

func embedTextsInBatches(t *testing.T, indexer *semantic.Indexer, texts []string) [][]float32 {
	t.Helper()
	const batchSize = 24
	vectors := make([][]float32, 0, len(texts))
	for start := 0; start < len(texts); start += batchSize {
		end := start + batchSize
		if end > len(texts) {
			end = len(texts)
		}
		batch, err := indexer.EmbedTextsContext(context.Background(), texts[start:end])
		if err != nil {
			t.Fatalf("embed real-model document batch %d:%d: %v", start, end, err)
		}
		vectors = append(vectors, batch...)
	}
	return vectors
}

func fp16TopKOverlap(left, right []fp16RankingEntry, limit int) int {
	if limit > len(left) {
		limit = len(left)
	}
	found := make(map[int]struct{}, limit)
	for index := 0; index < limit; index++ {
		found[left[index].id] = struct{}{}
	}
	matches := 0
	for index := 0; index < limit; index++ {
		if _, ok := found[right[index].id]; ok {
			matches++
		}
	}
	return matches
}
