package elephas

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"unicode"

	"github.com/google/uuid"
)

func (s *Service) CreateMemory(ctx context.Context, params CreateMemoryParams) (Memory, error) {
	if err := validateCreateMemory(params); err != nil {
		return Memory{}, err
	}

	memory, err := s.store.CreateMemory(ctx, params)
	if err != nil {
		return Memory{}, err
	}

	s.invalidateEntityContext(ctx, memory.EntityID)
	return memory, nil
}

func (s *Service) GetMemory(ctx context.Context, id uuid.UUID) (Memory, error) {
	return s.store.GetMemory(ctx, id)
}

func (s *Service) UpdateMemory(ctx context.Context, id uuid.UUID, patch MemoryPatch) (Memory, error) {
	if err := validateMemoryPatch(patch); err != nil {
		return Memory{}, err
	}

	current, err := s.store.GetMemory(ctx, id)
	if err != nil {
		return Memory{}, err
	}

	updated, err := s.store.UpdateMemory(ctx, id, patch)
	if err != nil {
		return Memory{}, err
	}

	s.invalidateEntityContext(ctx, current.EntityID)
	return updated, nil
}

func (s *Service) DeleteMemory(ctx context.Context, id uuid.UUID) error {
	current, err := s.store.GetMemory(ctx, id)
	if err != nil {
		return err
	}

	if err := s.store.DeleteMemory(ctx, id); err != nil {
		return err
	}

	s.invalidateEntityContext(ctx, current.EntityID)
	return nil
}

func (s *Service) ListMemories(ctx context.Context, filter MemoryFilter) (Page[Memory], error) {
	if filter.Limit == 0 {
		filter.Limit = 50
	}
	return s.store.ListMemories(ctx, filter)
}

func (s *Service) SearchMemories(ctx context.Context, query SearchQuery) ([]MemorySearchResult, error) {
	if strings.TrimSpace(query.Query) == "" {
		return nil, NewError(ErrorCodeInvalidRequest, "query is required", nil)
	}
	return s.store.SearchMemories(ctx, query)
}

func (s *Service) SearchMemoryGroups(ctx context.Context, query SearchQuery) (MemorySearchResponse, error) {
	if strings.TrimSpace(query.Query) == "" {
		return MemorySearchResponse{}, NewError(ErrorCodeInvalidRequest, "query is required", nil)
	}
	if err := validateMemorySearchGroupBy(query.GroupBy); err != nil {
		return MemorySearchResponse{}, err
	}

	results, err := s.store.SearchMemories(ctx, query)
	if err != nil {
		return MemorySearchResponse{}, err
	}

	groups, err := s.groupMemorySearchResults(ctx, query.GroupBy, results)
	if err != nil {
		return MemorySearchResponse{}, err
	}

	return MemorySearchResponse{
		Results: results,
		Groups:  groups,
	}, nil
}

func (s *Service) SearchPreferenceStrings(ctx context.Context, query PreferenceSearchQuery) ([]string, error) {
	limit := normalizePreferenceSearchLimit(query.Limit)
	topic := normalizedTopic(query.Topic)
	if topic == "" {
		topic = preferenceTopicFromQuery(query.Query)
	}

	category := MemoryCategoryPreference
	page, err := s.store.ListMemories(ctx, MemoryFilter{
		EntityID:       query.EntityID,
		Category:       &category,
		IncludeExpired: query.IncludeExpired,
		Limit:          limit,
	})
	if err != nil {
		return nil, err
	}

	values := make([]string, 0, len(page.Data))
	for _, memory := range page.Data {
		if topic != "" && !memoryHasTopic(memory, topic) {
			continue
		}
		values = append(values, memory.Content)
	}
	return values, nil
}

func (s *Service) CreateEntity(ctx context.Context, params CreateEntityParams) (Entity, error) {
	if err := validateCreateEntity(params); err != nil {
		return Entity{}, err
	}
	return s.store.CreateEntity(ctx, params)
}

func (s *Service) GetEntity(ctx context.Context, id uuid.UUID) (Entity, error) {
	return s.store.GetEntity(ctx, id)
}

func (s *Service) UpdateEntity(ctx context.Context, id uuid.UUID, patch EntityPatch) (Entity, error) {
	if err := validateEntityPatch(patch); err != nil {
		return Entity{}, err
	}

	entity, err := s.store.UpdateEntity(ctx, id, patch)
	if err != nil {
		return Entity{}, err
	}

	s.invalidateEntityContext(ctx, id)
	return entity, nil
}

func (s *Service) DeleteEntity(ctx context.Context, id uuid.UUID) error {
	if err := s.store.DeleteEntity(ctx, id); err != nil {
		return err
	}

	s.invalidateEntityContext(ctx, id)
	return nil
}

func (s *Service) ListEntities(ctx context.Context, filter EntityFilter) (Page[Entity], error) {
	if filter.Limit == 0 {
		filter.Limit = 50
	}
	return s.store.ListEntities(ctx, filter)
}

func (s *Service) CreateRelationship(ctx context.Context, params CreateRelationshipParams) (Relationship, error) {
	if err := validateCreateRelationship(params); err != nil {
		return Relationship{}, err
	}

	relationship, err := s.store.CreateRelationship(ctx, params)
	if err != nil {
		return Relationship{}, err
	}

	s.invalidateEntityContext(ctx, params.FromEntityID, params.ToEntityID)
	return relationship, nil
}

func (s *Service) GetRelationship(ctx context.Context, id uuid.UUID) (Relationship, error) {
	return s.store.GetRelationship(ctx, id)
}

func (s *Service) DeleteRelationship(ctx context.Context, id uuid.UUID) error {
	relationship, err := s.store.GetRelationship(ctx, id)
	if err != nil {
		return err
	}

	if err := s.store.DeleteRelationship(ctx, id); err != nil {
		return err
	}

	s.invalidateEntityContext(ctx, relationship.FromEntityID, relationship.ToEntityID)
	return nil
}

func (s *Service) ListRelationships(ctx context.Context, filter RelationshipFilter) (Page[Relationship], error) {
	if filter.Limit == 0 {
		filter.Limit = 50
	}
	return s.store.ListRelationships(ctx, filter)
}

func (s *Service) GetEntityContext(ctx context.Context, entityID uuid.UUID, depth int) (EntityContext, error) {
	if depth < 0 {
		return EntityContext{}, NewError(ErrorCodeInvalidRequest, "depth must be >= 0", nil)
	}
	if depth > 3 {
		return EntityContext{}, NewError(ErrorCodeInvalidRequest, "depth must be <= 3", nil)
	}

	if s.cache != nil {
		cached, ok, err := s.cache.GetEntityContext(ctx, entityID, depth)
		if err != nil {
			s.loggerFor(ctx, "cache").Warn("entity context cache read failed", "entity_id", entityID.String(), "error", err)
		}
		if ok {
			return cached, nil
		}
	}

	result, err := s.store.GetEntityContext(ctx, entityID, depth)
	if err != nil {
		return EntityContext{}, err
	}

	if s.cache != nil {
		if err := s.cache.SetEntityContext(ctx, entityID, depth, result); err != nil {
			s.loggerFor(ctx, "cache").Warn("entity context cache write failed", "entity_id", entityID.String(), "error", err)
		}
	}

	return result, nil
}

func (s *Service) FindPath(ctx context.Context, fromEntityID, toEntityID uuid.UUID, maxDepth int) ([]PathNode, error) {
	if maxDepth <= 0 {
		return nil, NewError(ErrorCodeInvalidRequest, "max_depth must be >= 1", nil)
	}
	if maxDepth > 6 {
		return nil, NewError(ErrorCodeInvalidRequest, "max_depth must be <= 6", nil)
	}
	return s.store.FindPath(ctx, fromEntityID, toEntityID, maxDepth)
}

func (s *Service) GetIngestSource(ctx context.Context, id uuid.UUID) (IngestSource, error) {
	return s.store.GetIngestSource(ctx, id)
}

func (s *Service) Stats(ctx context.Context) (Stats, error) {
	return s.store.Stats(ctx)
}

func (s *Service) invalidateEntityContext(ctx context.Context, entityIDs ...uuid.UUID) {
	if s.cache == nil {
		return
	}

	seen := make(map[uuid.UUID]struct{}, len(entityIDs))
	for _, entityID := range entityIDs {
		if entityID == uuid.Nil {
			continue
		}
		if _, ok := seen[entityID]; ok {
			continue
		}
		seen[entityID] = struct{}{}
		if err := s.cache.DeleteEntityContext(ctx, entityID); err != nil {
			s.loggerFor(ctx, "cache").Warn("entity context cache invalidation failed", "entity_id", entityID.String(), "error", err)
		}
	}
}

func validateCreateMemory(params CreateMemoryParams) error {
	if params.EntityID == uuid.Nil {
		return NewError(ErrorCodeInvalidRequest, "entity_id is required", nil)
	}
	if strings.TrimSpace(params.Content) == "" {
		return NewError(ErrorCodeInvalidRequest, "content is required", nil)
	}
	if err := validateMemoryCategory(params.Category); err != nil {
		return err
	}
	if params.Confidence < 0 || params.Confidence > 1 {
		return NewError(ErrorCodeInvalidRequest, "confidence must be between 0 and 1", nil)
	}
	return nil
}

func validateMemorySearchGroupBy(groupBy MemorySearchGroupBy) error {
	switch groupBy {
	case "", MemorySearchGroupByAuto, MemorySearchGroupByCategory, MemorySearchGroupByEntity, MemorySearchGroupByTopic:
		return nil
	default:
		return NewError(ErrorCodeInvalidRequest, "group_by must be auto, category, entity, or topic", nil)
	}
}

func validateMemoryPatch(patch MemoryPatch) error {
	if patch.Content != nil && strings.TrimSpace(*patch.Content) == "" {
		return NewError(ErrorCodeInvalidRequest, "content cannot be empty", nil)
	}
	if patch.Confidence != nil && (*patch.Confidence < 0 || *patch.Confidence > 1) {
		return NewError(ErrorCodeInvalidRequest, "confidence must be between 0 and 1", nil)
	}
	return nil
}

func (s *Service) groupMemorySearchResults(ctx context.Context, groupBy MemorySearchGroupBy, results []MemorySearchResult) ([]MemorySearchGroup, error) {
	if groupBy == "" {
		groupBy = MemorySearchGroupByAuto
	}

	groupsByKey := map[string]*MemorySearchGroup{}
	order := make([]string, 0)
	entityCache := map[uuid.UUID]Entity{}

	for _, result := range results {
		keys, err := s.groupKeysForMemorySearchResult(ctx, groupBy, result, entityCache)
		if err != nil {
			return nil, err
		}

		for _, key := range keys {
			group := groupsByKey[key.key]
			if group == nil {
				group = &MemorySearchGroup{
					Key:      key.key,
					Label:    key.label,
					Entity:   key.entity,
					Category: key.category,
					Topic:    key.topic,
				}
				groupsByKey[key.key] = group
				order = append(order, key.key)
			}

			group.Results = append(group.Results, result)
			group.Count++
			if result.Score > group.Score {
				group.Score = result.Score
			}
		}
	}

	groups := make([]MemorySearchGroup, 0, len(groupsByKey))
	for _, key := range order {
		groups = append(groups, *groupsByKey[key])
	}
	sort.SliceStable(groups, func(i, j int) bool {
		if groups[i].Score == groups[j].Score {
			return groups[i].Label < groups[j].Label
		}
		return groups[i].Score > groups[j].Score
	})
	return groups, nil
}

type memorySearchGroupKey struct {
	key      string
	label    string
	entity   *Entity
	category *MemoryCategory
	topic    string
}

func (s *Service) groupKeysForMemorySearchResult(ctx context.Context, groupBy MemorySearchGroupBy, result MemorySearchResult, entityCache map[uuid.UUID]Entity) ([]memorySearchGroupKey, error) {
	switch groupBy {
	case MemorySearchGroupByTopic:
		return topicGroupKeys(result), nil
	case MemorySearchGroupByCategory:
		category := result.Memory.Category
		return []memorySearchGroupKey{{
			key:      "category:" + string(category),
			label:    string(category),
			category: &category,
		}}, nil
	case MemorySearchGroupByEntity:
		entity, err := s.entityForSearchResult(ctx, result, entityCache)
		if err != nil {
			return nil, err
		}
		return []memorySearchGroupKey{{
			key:    "entity:" + entity.ID.String(),
			label:  entity.Name,
			entity: &entity,
		}}, nil
	default:
		keys := topicGroupKeys(result)
		if len(keys) > 0 {
			return keys, nil
		}
		category := result.Memory.Category
		return []memorySearchGroupKey{{
			key:      "category:" + string(category),
			label:    string(category),
			category: &category,
		}}, nil
	}
}

func (s *Service) entityForSearchResult(ctx context.Context, result MemorySearchResult, cache map[uuid.UUID]Entity) (Entity, error) {
	if result.Entity != nil {
		return *result.Entity, nil
	}
	if entity, ok := cache[result.Memory.EntityID]; ok {
		return entity, nil
	}
	entity, err := s.store.GetEntity(ctx, result.Memory.EntityID)
	if err != nil {
		return Entity{}, err
	}
	cache[result.Memory.EntityID] = entity
	return entity, nil
}

func topicGroupKeys(result MemorySearchResult) []memorySearchGroupKey {
	topics := memoryTopics(result.Memory)
	keys := make([]memorySearchGroupKey, 0, len(topics))
	for _, topic := range topics {
		keys = append(keys, memorySearchGroupKey{
			key:   "topic:" + topic,
			label: topic,
			topic: topic,
		})
	}
	return keys
}

func memoryTopics(memory Memory) []string {
	raw, ok := memory.Metadata["topics"]
	if !ok {
		return nil
	}

	seen := map[string]struct{}{}
	topics := make([]string, 0)
	add := func(value string) {
		topic := normalizedTopic(value)
		if topic == "" {
			return
		}
		if _, ok := seen[topic]; ok {
			return
		}
		seen[topic] = struct{}{}
		topics = append(topics, topic)
	}

	switch value := raw.(type) {
	case []string:
		for _, topic := range value {
			add(topic)
		}
	case []any:
		for _, topic := range value {
			if text, ok := topic.(string); ok {
				add(text)
			}
		}
	}

	return topics
}

func memoryHasTopic(memory Memory, topic string) bool {
	for _, candidate := range memoryTopics(memory) {
		if candidate == topic {
			return true
		}
	}
	return false
}

func normalizedTopic(value string) string {
	var builder strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(value)) {
		switch {
		case r == '_', unicode.IsLetter(r), unicode.IsDigit(r):
			builder.WriteRune(r)
		case unicode.IsSpace(r), r == '-':
			builder.WriteRune(' ')
		}
	}
	return strings.Join(strings.Fields(builder.String()), "_")
}

func preferenceTopicFromQuery(query string) string {
	fields := strings.Fields(strings.ToLower(query))
	kept := make([]string, 0, len(fields))
	for _, field := range fields {
		topic := normalizedTopic(field)
		switch topic {
		case "", "preference", "preferences", "prefer", "prefers", "like", "likes", "liked", "does", "this", "person":
			continue
		default:
			kept = append(kept, topic)
		}
	}
	if len(kept) == 1 {
		return kept[0]
	}
	return ""
}

func normalizePreferenceSearchLimit(limit int) int {
	if limit <= 0 {
		return 50
	}
	if limit > 500 {
		return 500
	}
	return limit
}

func validateCreateEntity(params CreateEntityParams) error {
	if strings.TrimSpace(params.Name) == "" {
		return NewError(ErrorCodeInvalidRequest, "name is required", nil)
	}
	if err := validateEntityType(params.Type); err != nil {
		return err
	}
	return nil
}

func validateEntityPatch(patch EntityPatch) error {
	if patch.Name != nil && strings.TrimSpace(*patch.Name) == "" {
		return NewError(ErrorCodeInvalidRequest, "name cannot be empty", nil)
	}
	if patch.Type != nil {
		if err := validateEntityType(*patch.Type); err != nil {
			return err
		}
	}
	return nil
}

func validateCreateRelationship(params CreateRelationshipParams) error {
	if params.FromEntityID == uuid.Nil || params.ToEntityID == uuid.Nil {
		return NewError(ErrorCodeInvalidRequest, "from_entity_id and to_entity_id are required", nil)
	}
	if strings.TrimSpace(params.Type) == "" {
		return NewError(ErrorCodeInvalidRequest, "type is required", nil)
	}
	if params.Weight != nil && (*params.Weight < 0 || *params.Weight > 1) {
		return NewError(ErrorCodeInvalidRequest, "weight must be between 0 and 1", nil)
	}
	return nil
}

func validateMemoryCategory(category MemoryCategory) error {
	switch category {
	case MemoryCategoryPreference, MemoryCategoryFact, MemoryCategoryRelationship, MemoryCategoryEvent, MemoryCategoryInstruction:
		return nil
	default:
		return NewError(ErrorCodeInvalidRequest, fmt.Sprintf("invalid memory category %q", category), nil)
	}
}

func validateEntityType(entityType EntityType) error {
	switch entityType {
	case EntityTypePerson, EntityTypeOrganization, EntityTypePlace, EntityTypeConcept, EntityTypeObject, EntityTypeAgent:
		return nil
	default:
		return NewError(ErrorCodeInvalidRequest, fmt.Sprintf("invalid entity type %q", entityType), nil)
	}
}
