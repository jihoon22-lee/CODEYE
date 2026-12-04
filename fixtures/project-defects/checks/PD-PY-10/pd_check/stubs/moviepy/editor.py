# Stand-in for the media library: records which time ranges the cutter takes from the input and
# writes nothing, so the check needs no codecs or media files.
subclips = []


class _Clip:
    def __init__(self, path=None, audio=True):
        self.path = path
        self.duration = 1000.0
        self.audio = None

    def subclip(self, start, end):
        subclips.append((round(float(start), 3), round(float(end), 3)))
        clip = _Clip(self.path)
        clip.duration = float(end) - float(start)
        return clip

    def close(self):
        pass

    def fx(self, func, *args, **kwargs):
        return self

    def write_audiofile(self, *args, **kwargs):
        pass

    def write_videofile(self, *args, **kwargs):
        pass


VideoFileClip = _Clip
AudioFileClip = _Clip
VideoClip = _Clip
AudioClip = _Clip


def concatenate_audioclips(clips):
    joined = _Clip()
    joined.duration = sum(c.duration for c in clips)
    return joined


concatenate_videoclips = concatenate_audioclips


class afx:
    @staticmethod
    def audio_normalize(clip):
        return clip
